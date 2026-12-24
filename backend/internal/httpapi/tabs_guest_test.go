package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/store"
)

func TestTabGuest(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable database")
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
	cfg := &config.Config{PublicBaseURL: "https://example.test", AnonAccountsEnabled: true, AnonIdentityTransport: "header", AnonSessionHeaderName: "X-Session", AnonSessionTTLDays: 30}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	router := NewRouter(&Server{Pool: pool, Auth: manager, Cfg: cfg, Store: st, Receipts: &largeNormalizedReceipt{data: []byte("photo")}, Extractor: &normalizedSizeExtractor{}})
	call := func(method, path, session string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		contentType := "application/json"
		if body == "upload" {
			form := multipart.NewWriter(&buf)
			file, _ := form.CreateFormFile("receipt", "source.jpg")
			file.Write([]byte("photo"))
			form.Close()
			contentType = form.FormDataContentType()
		} else if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("X-Session", session)
		req.Header.Set("X-Requested-With", "test")
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: want %d, got %d %s", method, path, want, rec.Code, rec.Body)
		}
		return rec
	}
	field := func(rec *httptest.ResponseRecorder, key string) string {
		t.Helper()
		var data map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		v, ok := data[key].(string)
		if !ok || v == "" {
			t.Fatalf("missing %s: %s", key, rec.Body)
		}
		return v
	}
	owner := call("GET", "/api/me", "", nil, 200).Header().Get("X-Session")
	other := call("GET", "/api/me", "", nil, 200).Header().Get("X-Session")
	makeBill := func() string { return field(call("POST", "/api/sessions", owner, nil, 201), "id") }
	first, second, private := makeBill(), makeBill(), makeBill()
	var ownerID string
	if err := pool.QueryRow(ctx, "SELECT owner_user_id::text FROM bill_sessions WHERE id=$1", first).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM users WHERE id=$1", ownerID)
	defer pool.Exec(ctx, "DELETE FROM bill_sessions WHERE owner_user_id=$1", ownerID)
	defer pool.Exec(ctx, "DELETE FROM tabs WHERE owner_user_id=$1", ownerID)
	created := call("POST", "/api/tabs", owner, map[string]any{"title": "Weekend", "billIds": []string{first, second}}, 201)
	id := field(created, "id")
	path := "/api/tabs/" + id
	view := field(call("POST", path+"/share", owner, nil, 200), "viewToken")
	call("POST", path+"/edit-link", other, nil, 404)
	link := field(call("POST", path+"/edit-link", owner, nil, 200), "editUrl")
	if link != field(call("POST", path+"/edit-link", owner, nil, 200), "editUrl") || link != field(call("GET", path, owner, nil, 200), "editUrl") {
		t.Fatal("edit URL unavailable")
	}
	token := strings.TrimPrefix(link, cfg.PublicBaseURL+"/edit/")
	edit := "/api/tab-edit/" + token
	call("GET", "/api/tab-edit/"+view, "", nil, 404)
	call("GET", "/api/tab-view/"+token, "", nil, 404)
	guest := call("GET", edit, "", nil, 200)
	if guest.Header().Get("X-Session") != "" || guest.Header().Get("Cache-Control") != "no-store" || strings.Contains(guest.Body.String(), view) || strings.Contains(guest.Body.String(), token) {
		t.Fatal("guest response leaked credentials")
	}
	csrf := httptest.NewRecorder()
	router.ServeHTTP(csrf, httptest.NewRequest("POST", edit+"/sessions", nil))
	if csrf.Code != 403 {
		t.Fatal("missing CSRF check")
	}
	call("PATCH", edit, "", map[string]any{"revision": field(created, "revision"), "billIds": []string{private}}, 400)
	call("PATCH", edit, "", map[string]any{"revision": field(created, "revision"), "title": "Trip"}, 200)
	call("GET", edit+"/sessions/"+private, owner, nil, 404)
	call("POST", edit+"/sessions/"+private+"/receipt", "", "upload", 404)
	call("POST", edit+"/sessions/"+first+"/share", "", nil, 404)
	call("DELETE", edit+"/sessions/"+first, "", nil, 405)
	call("PATCH", edit+"/sessions/"+first, "", map[string]string{"notes": "private"}, 400)
	call("PATCH", "/api/sessions/"+first, owner, map[string]string{"notes": "secret"}, 200)
	call("PATCH", edit+"/sessions/"+first, "", map[string]string{"title": "Breakfast"}, 200)
	if got := call("GET", edit+"/sessions/"+first, "", nil, 200).Body.String(); strings.Contains(got, "secret") || strings.Contains(got, "shareUrl") {
		t.Fatal("private bill fields exposed", got)
	}
	bill := field(call("POST", edit+"/sessions", "", nil, 201), "id")
	billPath := edit + "/sessions/" + bill
	call("GET", "/api/sessions/"+bill, other, nil, 404)
	call("GET", "/api/sessions/"+bill, owner, nil, 200)
	call("POST", billPath+"/receipt", "", "upload", 200)
	call("GET", billPath+"/receipt", "", nil, 200)
	call("POST", billPath+"/extract", "", nil, 200)
	extra := field(call("POST", billPath+"/dishes", "", map[string]any{"name": "Extra", "unitPriceCents": 200}, 200), "id")
	call("DELETE", edit+"/dishes/"+extra, "", nil, 200)
	if got := call("GET", billPath, "", nil, 200).Body.String(); !strings.Contains(got, `"subtotalCents":100`) {
		t.Fatal("stale subtotal after deletion", got)
	}
	person := field(call("POST", billPath+"/people", "", map[string]string{"name": "Pat"}, 201), "id")
	dish := field(call("POST", billPath+"/dishes", "", map[string]any{"name": "Tea", "unitPriceCents": 50}, 200), "id")
	changed := call("PATCH", edit+"/dishes/"+dish, "", map[string]int{"unitPriceCents": 60}, 200)
	if strings.Contains(changed.Body.String(), "editId") {
		t.Fatal("guest received an undo ID")
	}
	var history struct {
		RecentlyRemoved []store.RemovedDish
		RecentEdits     []store.DishEdit
	}
	detail := call("GET", "/api/sessions/"+bill, owner, nil, 200)
	if err := json.Unmarshal(detail.Body.Bytes(), &history); err != nil || len(history.RecentlyRemoved) != 1 || len(history.RecentEdits) != 1 {
		t.Fatalf("missing owner recovery options for guest changes: %s", detail.Body)
	}
	if got := call("GET", billPath, "", nil, 200).Body.String(); strings.Contains(got, "recentlyRemoved") || strings.Contains(got, "recentEdits") {
		t.Fatal("guest received owner history", got)
	}
	call("POST", billPath+"/dishes/restore", owner, map[string]string{"deletionId": history.RecentlyRemoved[0].DeletionID}, 404)
	call("POST", billPath+"/dishes/undo-edit", owner, map[string]string{"editId": history.RecentEdits[0].EditID}, 404)
	call("PATCH", edit+"/people/"+person, "", map[string]string{"name": "Sam"}, 200)
	portion := map[string]any{"dishId": dish, "personId": person, "shares": 1}
	call("PUT", edit+"/portions", "", portion, 200)
	call("PATCH", billPath, "", map[string]int{"totalPaidCents": 160}, 200)
	rev := field(call("GET", edit, "", nil, 200), "revision")
	group := map[string]any{"name": "Sam", "personIds": []string{person}}
	call("PUT", edit+"/people", "", map[string]any{"revision": rev, "people": []any{group}}, 200)
	pub := call("GET", "/api/tab-view/"+view, "", nil, 200).Body.String()
	if !strings.Contains(pub, `"knownTotalPaidCents":160`) || !strings.Contains(pub, "Breakfast") || !strings.Contains(pub, "Sam") || strings.Contains(pub, token) {
		t.Fatal(pub)
	}
	var public struct {
		Bills []struct {
			ReceiptKey *string `json:"receiptKey"`
		} `json:"bills"`
	}
	if err := json.Unmarshal([]byte(pub), &public); err != nil || len(public.Bills) != 3 || public.Bills[0].ReceiptKey != nil || public.Bills[2].ReceiptKey == nil || strings.Contains(pub, bill) || strings.Contains(pub, "normalized.jpg") {
		t.Fatalf("public photo projection: %s", pub)
	}
	photo := "/api/tab-view/" + view + "/receipts/" + *public.Bills[2].ReceiptKey
	image := call("GET", photo, "", nil, 200)
	if image.Body.String() != "photo" || image.Header().Get("Content-Type") != "image/jpeg" || image.Header().Get("Cache-Control") != "no-store" || image.Header().Get("X-Session") != "" {
		t.Fatal("invalid receipt response")
	}
	call("GET", photo+"x", owner, nil, 404)
	call("GET", "/api/tab-view/"+view+"/receipts/"+bill, "", nil, 404)
	call("GET", strings.Replace(photo, view, token, 1), "", nil, 404)
	rev = field(call("GET", path, owner, nil, 200), "revision")
	call("PATCH", path, owner, map[string]any{"revision": rev, "billIds": []string{first, second}}, 200)
	call("GET", photo, "", nil, 404)
	call("GET", billPath, "", nil, 404)
	call("POST", billPath+"/dishes", "", map[string]any{"name": "Extra", "unitPriceCents": 200}, 404)
	call("PATCH", edit+"/dishes/"+dish, "", map[string]int{"unitPriceCents": 70}, 404)
	call("DELETE", edit+"/dishes/"+dish, "", nil, 404)
	call("DELETE", edit+"/people/"+person, "", nil, 404)
	call("PUT", edit+"/portions", "", portion, 404)
	inFlight := store.WithTabGuest(ctx, store.TabGuest{TabID: id, OwnerID: ownerID, Token: token})
	if err := st.ApplyExtractedReceipt(inFlight, bill, ownerID, nil, store.SessionPatch{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("late scan allowed after removal", err)
	}
	next := field(call("POST", path+"/edit-link/rotate", owner, nil, 200), "editUrl")
	call("GET", edit, owner, nil, 404)
	if err := st.SetReceiptImagePath(inFlight, first, ownerID, "late.jpg"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("late upload allowed after rotation", err)
	}
	edit = "/api/tab-edit/" + strings.TrimPrefix(next, cfg.PublicBaseURL+"/edit/")
	call("GET", edit, "", nil, 200)
	if _, err := pool.Exec(ctx, `WITH added AS (INSERT INTO bill_sessions(owner_user_id) SELECT $1 FROM generate_series(1,48) RETURNING id)
		INSERT INTO tab_bills(tab_id,bill_id,sort_order) SELECT $2,id,1+row_number() OVER () FROM added`, ownerID, id); err != nil {
		t.Fatal(err)
	}
	call("POST", edit+"/sessions", "", nil, 409)
	call("POST", path+"/sessions", owner, nil, 409)
	call("DELETE", path+"/edit-link", owner, nil, 204)
	call("POST", edit+"/sessions", owner, nil, 404)
	call("GET", "/api/tab-view/"+view, "", nil, 200)
}
