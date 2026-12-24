package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/store"
)

func TestRestoreDishAPI(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to disposable Postgres")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg := &config.Config{AnonIdentityTransport: "header", AnonSessionHeaderName: "X-Test-Session", AnonSessionTTLDays: 1}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	router := NewRouter(&Server{Cfg: cfg, Auth: manager, Store: st, Pool: pool})
	var owner, other string
	for _, user := range []*string{&owner, &other} {
		if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(user); err != nil {
			t.Fatal(err)
		}
		defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, *user)
	}
	bill, err := st.CreateSession(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE id=$1`, bill.ID)
	dish, err := st.AddDish(ctx, bill.ID, owner, store.NewDish{Name: "Hidden", UnitPriceCents: 150})
	if err != nil {
		t.Fatal(err)
	}
	link, err := st.GetOrCreateShareToken(ctx, bill.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	request := func(user, method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		if user != "" {
			token, _, err := manager.CreateSessionFor(ctx, r, user)
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set(cfg.AnonSessionHeaderName, token)
		}
		r.Header.Set("X-Requested-With", "test")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	path := "/sessions/" + bill.ID
	t.Run("undo edit", func(t *testing.T) {
		var result struct{ EditID string }
		patch := func(price string) string {
			raw := request(owner, "PATCH", "/dishes/"+dish.ID, `{"unitPriceCents":`+price+`}`, 200)
			if err := json.Unmarshal([]byte(raw), &result); err != nil || result.EditID == "" {
				t.Fatalf("patch: %s", raw)
			}
			return `{"editId":"` + result.EditID + `"}`
		}
		first := patch("200")
		second := patch("300")
		for _, body := range []string{request("", "GET", "/view/"+*link.Token, "", 200), request(owner, "GET", "/me/bills", "", 200)} {
			if strings.Contains(body, "recentEdits") || strings.Contains(body, result.EditID) {
				t.Fatalf("exposed history: %s", body)
			}
		}
		endpoint := path + "/dishes/undo-edit"
		request(owner, "POST", endpoint, "{}", 400)
		request(other, "POST", endpoint, second, 404)
		request(owner, "POST", endpoint, first, 409)
		request(owner, "POST", endpoint, second, 204)
		request(owner, "POST", endpoint, second, 404)
		request(owner, "POST", endpoint, first, 204)
		if got := request(owner, "GET", path, "", 200); !strings.Contains(got, `"recentEdits":[]`) || !strings.Contains(got, `"subtotalCents":150`) {
			t.Fatalf("undo: %s", got)
		}
	})
	request(owner, "DELETE", "/dishes/"+dish.ID, "", 200)
	var detail struct{ RecentlyRemoved []store.RemovedDish }
	if err := json.Unmarshal([]byte(request(owner, "GET", path, "", 200)), &detail); err != nil || len(detail.RecentlyRemoved) != 1 {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	deletion := detail.RecentlyRemoved[0]
	for _, body := range []string{request("", "GET", "/view/"+*link.Token, "", 200), request(owner, "GET", "/me/bills", "", 200)} {
		if strings.Contains(body, "recentlyRemoved") || strings.Contains(body, deletion.DeletionID) || strings.Contains(body, "Hidden") {
			t.Fatalf("leaked removed item: %s", body)
		}
	}
	restore := path + "/dishes/restore"
	body := `{"deletionId":"` + deletion.DeletionID + `"}`
	request(owner, "POST", restore, "{}", 400)
	request(other, "POST", restore, body, 404)
	request(owner, "POST", restore, body, 204)
	request(owner, "POST", restore, body, 404)
	if got := request(owner, "GET", path, "", 200); !strings.Contains(got, `"recentlyRemoved":[]`) || !strings.Contains(got, "Hidden") {
		t.Fatalf("restore: %s", got)
	}
}
