package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/store"
)

func TestAgentHTTPBoundary(t *testing.T) {
	const origin = "https://staging.example"
	cfg := &config.Config{PublicBaseURL: origin}
	router := NewRouter(&Server{Cfg: cfg})
	fetch := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	for _, path := range []string{"/agent.md", "/llms.txt"} {
		if fetch("GET", path).Code != 404 || fetch("HEAD", path).Code != 404 {
			t.Fatalf("disabled guide visible at %s", path)
		}
	}
	cfg.AgentEnabled = true
	guide := fetch("GET", "/agent.md").Body.String()
	if !strings.Contains(guide, origin+"/api/agent/v1/") || strings.Contains(guide, "share.simeon.dev") {
		t.Fatal("wrong guide origin")
	}
	for path, typ := range map[string]string{"/agent.md": "text/markdown", "/llms.txt": "text/plain"} {
		for _, method := range []string{"GET", "HEAD"} {
			w := fetch(method, path)
			if w.Code != 200 || w.Header().Get("Content-Type") != typ+"; charset=utf-8" || w.Header().Get("Set-Cookie") != "" ||
				(method == "HEAD" && w.Body.Len() != 0) || (method == "GET" && w.Body.String() != guide) {
				t.Fatalf("unexpected guide response to %s %s", method, path)
			}
		}
	}
	token := "te_canary" + strings.Repeat("a", 37)
	for _, tt := range []struct {
		path, body, origin, auth string
		status                   int
	}{
		{"open_tab", `{"editUrl":"https://elsewhere.invalid/edit/` + token + `"}`, "", "", 400},
		{"open_tab", `{"editUrl":"https://staging.example/edit/` + token + `?x=1"}`, "", "", 400},
		{"open_tab", `{"editUrl":"https://staging.example/edit/` + token + `"}`, "", "canary", 400},
		{"get_tab?key=canary", "{}", "", "", 400},
		{"get_tab", "{}", "https://elsewhere.invalid", "canary", 403},
		{"open_account", `{"token":"canary"}`, "", "canary", 400},
		{"get_bill", `{"billId":null}`, "", "canary", 400},
		{"edit_bill", `{"dryRun":true,"dryRun":false}`, "", "canary", 400},
		{"get_tab", "{}", "", "", 401},
	} {
		r := httptest.NewRequest("POST", "/api/agent/v1/"+tt.path, strings.NewReader(tt.body))
		r.Header.Set("Cookie", "share_sid=canary")
		r.Header.Set("Content-Type", "application/json")
		if tt.auth != "" {
			r.Header.Set("Authorization", "Bearer "+tt.auth)
		}
		if tt.origin != "" {
			r.Header.Set("Origin", tt.origin)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tt.status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "canary") || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s: %d %s", tt.path, w.Code, w.Body)
		}
	}
}

func TestAgentReferenceScopeAndRetry(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to disposable Postgres")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := &Server{Cfg: &config.Config{AgentEnabled: true}, Pool: pool, Store: store.New(pool)}
	var owner string
	if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id=$1`, owner)
	router := NewRouter(s)
	call := func(op, auth, body string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/agent/v1/"+op, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+auth)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var out map[string]any
		if w.Code != want || strings.Contains(w.Body.String(), auth) || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s status %d want %d or leaked credentials", op, w.Code, want)
		}
		return out
	}
	_, reader, err := s.Store.CreateAgentToken(ctx, owner, "reader", "read", false, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	account := call("open_account", reader, "{}", 200)
	if _, included := account["guide"]; included {
		t.Fatal("guide should only be returned on request")
	}
	ref := account["accountRef"].(string)
	call("list_tabs", ref, "{}", 200)
	call("begin_receipt_upload", ref, "{}", 403)
	call("create_bill", ref, "{}", 403)
	tok, manager, err := s.Store.CreateAgentToken(ctx, owner, "editor", "manage", false, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM agent_requests WHERE binding=$1`, agentBinding(tok.ID))
	ref = call("open_account", manager, "{}", 200)["accountRef"].(string)
	call("delete_bill", ref, `{"dryRun":true}`, 403)
	body := `{"title":"Lunch","people":{"add":[{"name":"Jo","key":"jo"}]},"requestId":"` + uuid.NewString() + `"}`
	first := call("create_bill", ref, body, 201)
	s.agents.byRef[ref] = agentAccess{expires: time.Now().Add(-time.Hour)}
	call("list_bills", ref, "{}", 401)
	ref = call("open_account", manager, "{}", 200)["accountRef"].(string)
	replay := call("create_bill", ref, strings.Replace(body, `"name":"Jo","key":"jo"`, `"key":"jo","name":"Jo"`, 1), 201)
	if replay["replayed"] != true || replay["billId"] != first["billId"] {
		t.Fatal("lost replay across reference renewal")
	}
	call("create_bill", ref, strings.Replace(body, "Lunch", "Dinner", 1), 409)
	defer pool.Exec(ctx, `DELETE FROM tabs WHERE owner_user_id=$1`, owner)
	empty := call("create_bill", ref, `{"title":"Empty","totalPaidCents":0,"requestId":"`+uuid.NewString()+`"}`, 201)
	tab := call("create_tab", ref, `{"title":"Weekend","billIds":["`+empty["billId"].(string)+`"],"requestId":"`+uuid.NewString()+`"}`, 201)
	if tab["provisional"] != true {
		t.Fatal("a zero total alone must not complete an empty bill")
	}
	if err := s.Store.RevokeAgentToken(ctx, owner, tok.ID); err != nil {
		t.Fatal(err)
	}
	call("create_bill", ref, body, 401)
}
