package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/ratelimit"
	"share/backend/internal/store"
)

func TestTabsAPI(t *testing.T) {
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
	t.Cleanup(pool.Close)
	cfg := &config.Config{PublicBaseURL: "https://app.example", AnonIdentityTransport: "header", AnonSessionHeaderName: "X-Session", AnonSessionTTLDays: 30}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(&Server{Pool: pool, Cfg: cfg, Auth: manager, Store: store.New(pool)})
	var owner, other string
	for _, p := range []*string{&owner, &other} {
		if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(p); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM tabs WHERE owner_user_id IN ($1,$2)`, owner, other)
		_, _ = pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id IN ($1,$2)`, owner, other)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1,$2)`, owner, other)
	})
	ownerToken, otherToken := "owner-"+owner, "other-"+other
	for _, entry := range []struct{ id, token string }{{owner, ownerToken}, {other, otherToken}} {
		h := sha256.Sum256([]byte(entry.token))
		if _, err = pool.Exec(ctx, `INSERT INTO sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 day')`, entry.id, h[:]); err != nil {
			t.Fatal(err)
		}
	}
	call := func(method, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("X-Session", token)
		}
		req.Header.Set("X-Requested-With", "test")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	checkHasBills := func(token string, want bool) {
		t.Helper()
		var me meResponse
		if err := json.Unmarshal(call("GET", "/api/me", token, nil, 200).Body.Bytes(), &me); err != nil || me.HasBills != want {
			t.Fatalf("hasBills = %t, want %t, err = %v", me.HasBills, want, err)
		}
	}
	checkHasBills(ownerToken, false)
	var bills [3]string
	for i := range bills {
		who := owner
		if i == 2 {
			checkHasBills(ownerToken, true)
			checkHasBills(otherToken, false)
			who = other
		}
		if err = pool.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id,title,total_paid_cents) VALUES($1,$2,$3) RETURNING id::text`, who, fmt.Sprintf("Bill %d", i), []any{int64(101), nil, int64(10)}[i]).Scan(&bills[i]); err != nil {
			t.Fatal(err)
		}
	}
	billTokenHash := sha256.Sum256([]byte("bv_private_bill_token"))
	if _, err = pool.Exec(ctx, `UPDATE bill_sessions SET notes='private-source-note',view_token_hash=$2,share_token='bv_private_bill_token' WHERE id=$1`, bills[0], billTokenHash[:]); err != nil {
		t.Fatal(err)
	}
	var people [3]string
	for i := range people {
		bill := bills[0]
		name := " Alice "
		order := i
		if i == 2 {
			bill = bills[1]
			name = "alice"
			order = 0
		}
		if i == 1 {
			name = "Bob"
		}
		if err = pool.QueryRow(ctx, `INSERT INTO people(session_id,name,sort_order) VALUES($1,$2,$3) RETURNING id::text`, bill, name, order).Scan(&people[i]); err != nil {
			t.Fatal(err)
		}
	}
	var dish string
	if err = pool.QueryRow(ctx, `INSERT INTO dishes(session_id,name,unit_price_cents) VALUES($1,'Dinner',100) RETURNING id::text`, bills[0]).Scan(&dish); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = pool.Exec(ctx, `INSERT INTO portions(dish_id,person_id,shares) VALUES($1,$2,1)`, dish, people[i]); err != nil {
			t.Fatal(err)
		}
	}
	call("POST", "/api/tabs", ownerToken, map[string]any{"title": "X", "billIds": []string{}}, 400)
	call("POST", "/api/tabs", ownerToken, map[string]any{"title": "X", "billIds": bills[2:]}, 404)
	first := call("POST", "/api/tabs", ownerToken, map[string]any{"title": "Trip", "billIds": bills[:1]}, 201)
	var trip tabDetail
	if err := json.Unmarshal(first.Body.Bytes(), &trip); err != nil || len(trip.Bills) != 1 || trip.Bills[0].ID != bills[0] || trip.ShareExists || trip.Totals.Pending != 101 {
		t.Fatalf("expected a private one-bill Tab with unconfirmed people: %s", first.Body.String())
	}
	call("DELETE", "/api/tabs/"+trip.ID, ownerToken, nil, 204)
	call("POST", "/api/tabs", ownerToken, map[string]any{"title": "X", "billIds": []string{bills[0], bills[0]}}, 400)
	call("POST", "/api/tabs", ownerToken, map[string]any{"title": "X", "billIds": []string{bills[0], bills[2]}}, 404)
	call("POST", "/api/tabs", ownerToken, map[string]any{"title": "bad\x00title", "billIds": bills[:2]}, 400)
	rec := call("POST", "/api/tabs", ownerToken, map[string]any{"title": " Dinner ", "billIds": bills[:2]}, 201)
	var d tabDetail
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Title != "Dinner" || d.Totals.Subtotal != 100 || d.Totals.Known != 101 || d.Totals.Allocated != 101 || d.Totals.Pending != 101 || d.Totals.Missing != 1 || d.BillPeople[0].Owed != 51 || d.BillPeople[1].Owed != 50 {
		t.Fatalf("unexpected initial detail: %+v / %+v", d.Totals, d.BillPeople)
	}
	if len(d.Suggestions) != 2 || len(d.Suggestions[0].PersonIDs) != 2 {
		t.Fatalf("suggestions: %+v", d.Suggestions)
	}
	path := "/api/tabs/" + d.ID
	call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"name": "Empty", "personIds": []string{}}}}, 400)
	call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "notes": "bad\x00notes"}, 400)
	call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "title": "bad\x00title"}, 400)
	call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"name": "bad\x00name", "personIds": people[:]}}}, 400)
	call("GET", path, otherToken, nil, 404)
	call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"name": "Alice", "personIds": []string{people[0]}}}}, 409)
	rec = call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"name": "Alice", "personIds": []string{people[0], people[2]}}, map[string]any{"name": "Bob", "personIds": []string{people[1]}}}}, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Totals.Mapped != 101 || d.Totals.Pending != 0 || d.People[0].Owed != 51 {
		t.Fatalf("mapped: %+v", d)
	}
	t.Run("new Tab bills start with active confirmed people", func(t *testing.T) {
		// Start from the same bills as Dinner, with independent identities.
		var tab tabDetail
		read := func(rec *httptest.ResponseRecorder) {
			t.Helper()
			tab = tabDetail{}
			if err := json.Unmarshal(rec.Body.Bytes(), &tab); err != nil {
				t.Fatal(err)
			}
		}
		read(call("POST", "/api/tabs", ownerToken, map[string]any{"title": "Trip", "billIds": bills[:2]}, 201))
		url := "/api/tabs/" + tab.ID
		read(call("PUT", url+"/people", ownerToken, map[string]any{"revision": tab.Revision, "people": []any{
			map[string]any{"name": "Alex", "personIds": []string{people[0], people[2]}},
			map[string]any{"name": "Alex", "personIds": []string{people[1]}},
		}}, 200))
		first, second := tab.People[0].ID, tab.People[1].ID
		if _, err := pool.Exec(ctx, `INSERT INTO tab_people(tab_id,name,sort_order) VALUES($1,'Inactive',2)`, tab.ID); err != nil {
			t.Fatal(err)
		}
		var pending struct{ ID string }
		add := call("POST", "/api/sessions/"+bills[0]+"/people", ownerToken, map[string]string{"name": "Pending"}, 201)
		if err := json.Unmarshal(add.Body.Bytes(), &pending); err != nil {
			t.Fatal(err)
		}
		var link struct{ EditURL string }
		if err := json.Unmarshal(call("POST", url+"/edit-link", ownerToken, nil, 200).Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}
		guest := "/api/tab-edit/" + strings.TrimPrefix(link.EditURL, cfg.PublicBaseURL+"/edit/")
		call("POST", url+"/sessions", otherToken, nil, 404)
		for _, editor := range []struct{ path, token string }{{url, ownerToken}, {guest, ""}} {
			var created struct{ ID string }
			rec := call("POST", editor.path+"/sessions", editor.token, nil, 201)
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
				t.Fatalf("missing bill ID: %s", rec.Body)
			}
			read(call("GET", url, ownerToken, nil, 200))
			added := tab.Bills[len(tab.Bills)-1]
			if added.ID != created.ID || added.PeopleCount != 2 || added.PayerID != nil || added.DishCount != 0 || tab.Totals.PendingPeople != 1 {
				t.Fatalf("unexpected new bill: %+v, totals %+v", added, tab.Totals)
			}
			copies := tab.BillPeople[len(tab.BillPeople)-2:]
			for i, want := range []string{first, second} {
				p := copies[i]
				if p.BillID != created.ID || p.Name != "Alex" || p.TabPersonID == nil || *p.TabPersonID != want || p.Owed != 0 {
					t.Fatalf("wrong participant or mapping: %+v", p)
				}
			}
			call("DELETE", "/api/people/"+copies[0].ID, ownerToken, nil, 200)
			read(call("GET", url, ownerToken, nil, 200))
			if tab.Bills[len(tab.Bills)-1].PeopleCount != 1 || tab.Bills[0].PeopleCount != 3 {
				t.Fatal("removing a copy should affect only the new bill")
			}
		}
		// Leave the shared fixtures intact for the remaining scenarios.
		call("DELETE", "/api/people/"+pending.ID, ownerToken, nil, 200)
		call("DELETE", url, ownerToken, nil, 204)
	})
	t.Run("payers and repayments", func(t *testing.T) {
		var tab tabDetail
		read := func(rec *httptest.ResponseRecorder) {
			t.Helper()
			tab = tabDetail{}
			if err := json.Unmarshal(rec.Body.Bytes(), &tab); err != nil {
				t.Fatal(err)
			}
		}
		read(call("POST", "/api/tabs", ownerToken, map[string]any{"title": "Payments", "billIds": bills[:2]}, 201))
		url := "/api/tabs/" + tab.ID
		read(call("PUT", url+"/people", ownerToken, map[string]any{"revision": tab.Revision, "people": tab.Suggestions}, 200))
		alice, bob := tab.People[0].ID, tab.People[1].ID
		patch := func(key string, value any, status int) {
			t.Helper()
			result := call("PATCH", url, ownerToken, map[string]any{"revision": tab.Revision, key: value}, status)
			if status == 200 {
				read(result)
			}
		}
		payer := func(bill, person string) map[string]string {
			return map[string]string{"billId": bill, "personId": person}
		}
		patch("payer", payer(bills[2], alice), 400)
		patch("payer", payer(bills[0], d.People[0].ID), 400)
		patch("payer", payer(bills[0], alice), 200)
		if tab.People[0].Balance != nil || len(tab.Payments) != 0 {
			t.Fatal("incomplete Tab has balances or payments")
		}
		patch("billIds", bills[:1], 200)
		check := func(want int64) {
			t.Helper()
			if tab.People[0].Balance == nil || *tab.People[0].Balance != want || *tab.People[1].Balance != -want || tab.People[0].Owed != 51 || tab.Totals.Known != 101 {
				t.Fatalf("wrong balance or gross share: %+v", tab)
			}
		}
		check(50)
		patch("payment", tabPaymentInput{alice, alice, 10}, 400)
		patch("payment", tabPaymentInput{bob, alice, 0}, 400)
		patch("payment", tabPaymentInput{bob, alice, -1}, 400)
		patch("payment", tabPaymentInput{bob, d.People[0].ID, 10}, 400)
		part := tabPaymentInput{bob, alice, 19}
		request := map[string]any{"revision": tab.Revision, "payment": part}
		call("PATCH", url, otherToken, request, 404)
		patch("payment", part, 200)
		call("PATCH", url, ownerToken, request, 409)
		read(call("GET", url, ownerToken, nil, 200))
		check(31)
		if len(tab.Payments) != 1 || tab.Payments[0].tabPaymentInput != part || tab.Payments[0].Created.IsZero() {
			t.Fatal(tab.Payments)
		}
		var link struct {
			Token string `json:"viewToken"`
		}
		if err := json.Unmarshal(call("POST", url+"/share", ownerToken, nil, 200).Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}
		publicPath := "/api/tab-view/" + link.Token
		public := call("GET", publicPath, "", nil, 200).Body.String()
		for _, private := range []string{alice, bob, bills[0], tab.Payments[0].ID, "payments", "payerId", "fromId", "toId"} {
			if strings.Contains(public, private) {
				t.Fatalf("public leak: %s", public)
			}
		}
		if !strings.Contains(public, `"payerName":"Alice"`) || !strings.Contains(public, `"balanceCents":31`) {
			t.Fatal(public)
		}
		var guestLink struct {
			URL string `json:"editUrl"`
		}
		if err := json.Unmarshal(call("POST", url+"/edit-link", ownerToken, nil, 200).Body.Bytes(), &guestLink); err != nil {
			t.Fatal(err)
		}
		guestPath := "/api/tab-edit/" + strings.TrimPrefix(guestLink.URL, cfg.PublicBaseURL+"/edit/")
		checkHistory := func() {
			t.Helper()
			for _, path := range []string{publicPath, guestPath} {
				body := call("GET", path, "", nil, 200).Body.Bytes()
				var view struct {
					History []sharedTabPayment `json:"paymentHistory"`
				}
				if err := json.Unmarshal(body, &view); err != nil || view.History == nil || len(view.History) != len(tab.Payments) {
					t.Fatalf("unexpected history: %s", body)
				}
				for i, p := range tab.Payments {
					entry := view.History[i]
					if entry.FromName != "Bob" || entry.ToName != "Alice" || entry.Amount != p.Amount || !entry.Created.Equal(p.Created) {
						t.Fatalf("unexpected payment: %+v", entry)
					}
					if bytes.Contains(body, []byte(p.ID)) || bytes.Contains(body, []byte(`"payments"`)) {
						t.Fatalf("owner payment data exposed: %s", body)
					}
				}
			}
		}
		checkHistory()
		if guest := call("GET", guestPath, "", nil, 200).Body.String(); !strings.Contains(guest, `"balanceCents":31`) {
			t.Fatal("guest balance", guest)
		}
		for key, value := range map[string]any{"payment": part, "payer": payer(bills[0], bob), "removePaymentId": tab.Payments[0].ID} {
			call("PATCH", guestPath, "", map[string]any{"revision": tab.Revision, key: value}, 400)
		}
		patch("payment", tabPaymentInput{bob, alice, 31}, 200)
		check(0)
		checkHistory()
		patch("removePaymentId", tab.Payments[0].ID, 200)
		check(31)
		patch("payer", payer(bills[0], ""), 200)
		if tab.Bills[0].PayerID != nil || tab.People[0].Balance != nil {
			t.Fatal("payer not cleared")
		}
		patch("payer", payer(bills[0], bob), 200)
		check(-70)
		call("PUT", url+"/people", ownerToken, map[string]any{"revision": tab.Revision, "people": []any{map[string]any{"id": alice, "name": "Alice", "personIds": people[:2]}}}, 422)
		patch("billIds", []string{}, 200)
		read(call("PUT", url+"/people", ownerToken, map[string]any{"revision": tab.Revision, "people": []any{}}, 200))
		if len(tab.People) != 2 || len(tab.Payments) != 1 {
			t.Fatal("lost payment after removing bills")
		}
		checkHistory()

		// Bob has no remaining bill. Giving Alice the same name must not
		// renumber either participant when the public roster hides Bob.
		patch("billIds", bills[1:2], 200)
		read(call("PUT", url+"/people", ownerToken, map[string]any{"revision": tab.Revision, "people": []any{
			map[string]any{"id": alice, "name": "Bob", "personIds": people[2:]},
		}}, 200))
		patch("payer", payer(bills[1], alice), 200)
		public = call("GET", publicPath, "", nil, 200).Body.String()
		guest := call("GET", guestPath, "", nil, 200).Body.String()
		for _, body := range []string{public, guest} {
			if !strings.Contains(body, `"fromName":"Bob · #2"`) || !strings.Contains(body, `"toName":"Bob · #1"`) {
				t.Fatalf("ambiguous payment: %s", body)
			}
		}
		if !strings.Contains(public, `"name":"Bob · #1"`) || strings.Contains(public, `"name":"Bob · #2"`) || !strings.Contains(public, `"payerName":"Bob · #1"`) {
			t.Fatalf("inconsistent public labels: %s", public)
		}
		if !strings.Contains(guest, `"displayName":"Bob · #1"`) || !strings.Contains(guest, `"displayName":"Bob · #2"`) {
			t.Fatalf("inconsistent guest labels: %s", guest)
		}
		patch("removePaymentId", tab.Payments[0].ID, 200)
		checkHistory()
		call("DELETE", url, ownerToken, nil, 204)
	})
	// Explicitly grouping two people from one bill combines its contribution.
	mappedID := d.People[0].ID
	rec = call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"id": mappedID, "name": "Combined", "personIds": people[:]}}}, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.People) != 1 || d.People[0].Owed != 101 || len(d.People[0].Contributions) != 2 || d.People[0].Contributions[0].Owed != 101 {
		t.Fatalf("uncombined contribution: %+v", d.People)
	}
	// Renames preserve confirmed mappings; rejected replacements are atomic.
	if _, err = pool.Exec(ctx, `UPDATE people SET name='Renamed' WHERE id=$1`, people[0]); err != nil {
		t.Fatal(err)
	}
	rec = call("GET", path, ownerToken, nil, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.BillPeople[0].Name != "Renamed" || d.BillPeople[0].TabPersonID == nil || *d.BillPeople[0].TabPersonID != mappedID {
		t.Fatal("rename lost mapping")
	}
	call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"id": bills[2], "name": "foreign", "personIds": people[:]}}}, 409)
	call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{map[string]any{"name": "duplicate", "personIds": []string{people[0], people[0], people[1], people[2]}}}}, 409)
	call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "billIds": nil}, 400)
	call("GET", "/api/tabs/not-a-uuid", ownerToken, nil, 400)
	// Membership is not exclusive across Tabs.
	second := call("POST", "/api/tabs", ownerToken, map[string]any{"title": "Second", "billIds": bills[:2]}, 201)
	var secondTab tabDetail
	if err = json.Unmarshal(second.Body.Bytes(), &secondTab); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/api/tabs/"+secondTab.ID+"/people", ownerToken, map[string]any{"revision": secondTab.Revision, "people": []any{map[string]any{"id": mappedID, "name": "wrong tab", "personIds": people[:]}}}, 409)
	resolve := "/api/tabs/" + secondTab.ID + "/people/resolve"
	call("POST", resolve, otherToken, map[string]any{"revision": secondTab.Revision, "personId": people[0]}, 404)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0], "tabPersonId": mappedID}, 404)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0], "name": " ", "extra": true}, 400)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0], "name": nil}, 400)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": uuid.NewString()}, 404)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": "bad"}, 400)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0], "name": strings.Repeat("界", 51)}, 400)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0], "name": "bad\x00name"}, 400)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0], "name": strings.Repeat("a", 1<<20)}, 400)
	csrfReq := httptest.NewRequest("POST", resolve, strings.NewReader(`{"revision":"x","personId":"`+people[0]+`"}`))
	csrfReq.Header.Set("X-Session", ownerToken)
	csrfRec := httptest.NewRecorder()
	router.ServeHTTP(csrfRec, csrfReq)
	if csrfRec.Code != 403 {
		t.Fatalf("resolve CSRF: %d", csrfRec.Code)
	}

	initialRevision := secondTab.Revision
	resolved := call("POST", resolve, ownerToken, map[string]any{"revision": initialRevision, "personId": strings.ToUpper(people[0])}, 200)
	if resolved.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("resolve cache policy")
	}
	if err = json.Unmarshal(resolved.Body.Bytes(), &secondTab); err != nil {
		t.Fatal(err)
	}
	if len(secondTab.People) != 1 || secondTab.People[0].Name != "Renamed" || secondTab.Totals.PendingPeople != 2 || secondTab.Revision == initialRevision {
		t.Fatalf("single resolution: %+v", secondTab)
	}
	call("POST", resolve, ownerToken, map[string]any{"revision": initialRevision, "personId": people[1]}, 409)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[0]}, 409)
	call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[1], "tabPersonId": secondTab.People[0].ID, "name": "No"}, 400)
	resolved = call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[1], "tabPersonId": strings.ToUpper(secondTab.People[0].ID)}, 200)
	if err = json.Unmarshal(resolved.Body.Bytes(), &secondTab); err != nil {
		t.Fatal(err)
	}
	if len(secondTab.People) != 1 || secondTab.Totals.PendingPeople != 1 {
		t.Fatalf("link resolution: %+v", secondTab)
	}
	resolved = call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": people[2], "name": "  Separate  "}, 200)
	if err = json.Unmarshal(resolved.Body.Bytes(), &secondTab); err != nil {
		t.Fatal(err)
	}
	if len(secondTab.People) != 2 || secondTab.People[1].Name != "Separate" || secondTab.Totals.PendingPeople != 0 {
		t.Fatalf("named resolution: %+v", secondTab)
	}
	// Competing resolutions preserve every other mapping and source record.
	var padded, blank, rival string
	for _, row := range []struct {
		name  string
		order int
		id    *string
	}{
		{"  Padded  ", 3, &padded}, {"   ", 4, &blank}, {"Rival", 5, &rival},
	} {
		if err = pool.QueryRow(ctx, `INSERT INTO people(session_id,name,sort_order) VALUES($1,$2,$3) RETURNING id::text`, bills[0], row.name, row.order).Scan(row.id); err != nil {
			t.Fatal(err)
		}
	}
	refresh := call("GET", "/api/tabs/"+secondTab.ID, ownerToken, nil, 200)
	if err = json.Unmarshal(refresh.Body.Bytes(), &secondTab); err != nil {
		t.Fatal(err)
	}
	before := secondTab
	sourceRecords := func() string {
		t.Helper()
		var records string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(p) ORDER BY p.id), '[]'::jsonb)::text FROM people p WHERE p.session_id=ANY($1::uuid[])`, bills[:2]).Scan(&records); err != nil {
			t.Fatal(err)
		}
		return records
	}
	originalRecords := sourceRecords()
	call("POST", resolve, ownerToken, map[string]any{"revision": before.Revision, "personId": blank}, 400)
	type resolveResult struct {
		person string
		rec    *httptest.ResponseRecorder
	}
	start := make(chan struct{})
	results := make(chan resolveResult, 2)
	for _, person := range []string{padded, rival} {
		go func(person string) {
			body, _ := json.Marshal(map[string]any{"revision": before.Revision, "personId": person})
			req := httptest.NewRequest("POST", resolve, bytes.NewReader(body))
			req.Header.Set("X-Session", ownerToken)
			req.Header.Set("X-Requested-With", "test")
			<-start
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			results <- resolveResult{person, rec}
		}(person)
	}
	close(start)
	winner := ""
	for i := 0; i < 2; i++ {
		result := <-results
		switch result.rec.Code {
		case 200:
			if winner != "" {
				t.Fatal("both resolutions succeeded")
			}
			winner = result.person
		case 409:
		default:
			t.Fatalf("concurrent resolution: %d %s", result.rec.Code, result.rec.Body.String())
		}
	}
	if winner == "" {
		t.Fatal("no concurrent resolution succeeded")
	}
	refresh = call("GET", "/api/tabs/"+secondTab.ID, ownerToken, nil, 200)
	secondTab = tabDetail{}
	if err = json.Unmarshal(refresh.Body.Bytes(), &secondTab); err != nil {
		t.Fatal(err)
	}
	if len(secondTab.People) != len(before.People)+1 {
		t.Fatalf("orphan or missing canonical: before=%+v after=%+v", before.People, secondTab.People)
	}
	for i, p := range before.People {
		if secondTab.People[i].ID != p.ID {
			t.Fatalf("canonical changed: %+v", secondTab.People)
		}
	}
	newID := secondTab.People[len(before.People)].ID
	for i, old := range before.BillPeople {
		current := secondTab.BillPeople[i]
		if current.ID != old.ID || current.BillID != old.BillID || current.Name != old.Name || current.Owed != old.Owed {
			t.Fatalf("source changed: before=%+v after=%+v", old, current)
		}
		if old.ID == winner {
			if old.TabPersonID != nil || current.TabPersonID == nil || *current.TabPersonID != newID {
				t.Fatalf("winner mapping: %+v", current)
			}
		} else if (old.TabPersonID == nil) != (current.TabPersonID == nil) || (old.TabPersonID != nil && *old.TabPersonID != *current.TabPersonID) {
			t.Fatalf("other mapping changed: before=%+v after=%+v", old, current)
		}
	}
	if sourceRecords() != originalRecords {
		t.Fatal("source database records changed")
	}
	if len(secondTab.BillPeople) != len(before.BillPeople) {
		t.Fatal("source roster changed")
	}
	if winner == padded && secondTab.People[len(before.People)].Name != "Padded" {
		t.Fatalf("default name not trimmed: %+v", secondTab.People)
	}
	// Ensure padded defaults are tested regardless of which request won the race.
	if winner != padded {
		resolved = call("POST", resolve, ownerToken, map[string]any{"revision": secondTab.Revision, "personId": padded}, 200)
		if err = json.Unmarshal(resolved.Body.Bytes(), &secondTab); err != nil {
			t.Fatal(err)
		}
		if secondTab.People[len(secondTab.People)-1].Name != "Padded" {
			t.Fatalf("default name not trimmed: %+v", secondTab.People)
		}
	}
	// Remove the added sources to leave the rest of this test unchanged.
	if _, err = pool.Exec(ctx, `DELETE FROM people WHERE id=ANY($1::uuid[])`, []string{padded, blank, rival}); err != nil {
		t.Fatal(err)
	}
	call("DELETE", "/api/tabs/"+secondTab.ID, ownerToken, nil, 204)
	oldRev := d.Revision
	var added string
	if err = pool.QueryRow(ctx, `INSERT INTO people(session_id,name,sort_order) VALUES($1,'New',3) RETURNING id::text`, bills[0]).Scan(&added); err != nil {
		t.Fatal(err)
	}
	call("PATCH", path, ownerToken, map[string]any{"revision": oldRev, "title": "stale"}, 409)
	rec = call("GET", path, ownerToken, nil, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Totals.PendingPeople != 1 {
		t.Fatalf("pending: %+v", d.Totals)
	}
	call("POST", path+"/share", otherToken, nil, 404)
	call("POST", path+"/share/rotate", otherToken, nil, 404)
	call("DELETE", path+"/share", otherToken, nil, 404)
	share := call("POST", path+"/share", ownerToken, nil, 200)
	var link struct {
		Token string `json:"viewToken"`
	}
	if err = json.Unmarshal(share.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	patched := call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "title": "Draft saved", "notes": "Notes saved"}, 200)
	if err = json.Unmarshal(patched.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	same := call("POST", path+"/share", ownerToken, nil, 200)
	if !strings.Contains(same.Body.String(), link.Token) {
		t.Fatal("share not idempotent")
	}
	pub := call("GET", "/api/tab-view/"+link.Token, "", nil, 200)
	if pub.Header().Get("Set-Cookie") != "" || pub.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("public identity/cache leak")
	}
	for _, secret := range append(append([]string{d.ID, link.Token, "private-source-note", "bv_private_bill_token"}, bills[:]...), people[:]...) {
		if strings.Contains(pub.Body.String(), secret) {
			t.Fatalf("public leak %q: %s", secret, pub.Body.String())
		}
	}
	if !strings.Contains(pub.Body.String(), `"name":"New"`) || strings.Contains(pub.Body.String(), `New (Bill`) {
		t.Fatalf("public pending name: %s", pub.Body.String())
	}
	if !strings.Contains(pub.Body.String(), `"pending":true`) {
		t.Fatal("missing pending row")
	}
	call("POST", path+"/share/rotate", otherToken, nil, 404)
	call("DELETE", path+"/share", otherToken, nil, 404)
	call("GET", "/api/tab-view/"+link.Token, "", nil, 200)
	rotated := call("POST", path+"/share/rotate", ownerToken, nil, 200)
	var next struct {
		Token string `json:"viewToken"`
	}
	_ = json.Unmarshal(rotated.Body.Bytes(), &next)
	if next.Token == link.Token {
		t.Fatal("token did not rotate")
	}
	call("GET", "/api/tab-view/"+link.Token, "", nil, 404)
	call("DELETE", path+"/share", ownerToken, nil, 204)
	call("GET", "/api/tab-view/"+next.Token, "", nil, 404)
	patched = call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "notes": "Still saved"}, 200)
	if err = json.Unmarshal(patched.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	call("GET", "/api/tab-view/"+next.Token, "", nil, 404)
	if d.ShareExists || d.ShareURL != nil {
		t.Fatal("metadata save reactivated sharing")
	}
	// Deleting a source person cascades its mapping and invalidates the editor.
	if _, err = pool.Exec(ctx, `DELETE FROM people WHERE id=$1`, people[1]); err != nil {
		t.Fatal(err)
	}
	call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "title": "stale deletion"}, 409)
	rec = call("GET", path, ownerToken, nil, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	rec = call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "billIds": []string{}}, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Bills) != 0 || len(d.BillPeople) != 0 || d.Totals.Complete {
		t.Fatal("empty membership not saved")
	}
	rec = call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "billIds": []string{bills[0]}}, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Bills) != 1 || len(d.BillPeople) != 2 {
		t.Fatalf("one-bill saved tab invalid: %+v", d)
	}
	list := call("GET", "/api/me/tabs", ownerToken, nil, 200)
	var items []struct {
		ID        string `json:"id"`
		BillCount int    `json:"billCount"`
	}
	if err = json.Unmarshal(list.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != d.ID || items[0].BillCount != 1 {
		t.Fatalf("tab list: %s", list.Body.String())
	}
	call("GET", "/api/view/bv_private_bill_token", "", nil, 200)
	call("DELETE", "/api/sessions/"+bills[0], otherToken, nil, 404)
	call("DELETE", "/api/sessions/"+bills[0], ownerToken, nil, 204)
	call("GET", "/api/view/bv_private_bill_token", "", nil, 404)
	call("PUT", path+"/people", ownerToken, map[string]any{"revision": d.Revision, "people": []any{}}, 409)
	call("PATCH", path, ownerToken, map[string]any{"revision": d.Revision, "title": "stale after bill deletion"}, 409)
	rec = call("GET", path, ownerToken, nil, 200)
	if err = json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Bills) != 0 || len(d.BillPeople) != 0 || d.Totals.Complete {
		t.Fatal("source bill deletion did not leave an empty saved tab")
	}
	call("DELETE", path, ownerToken, nil, 204)
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM bill_sessions WHERE id=$1`, bills[1]).Scan(&count); err != nil || count != 1 {
		t.Fatal("deleting tab deleted bill")
	}
}
func TestTabNameKey(t *testing.T) {
	if tabNameKey("  E\u0301  Li  ") != tabNameKey("é li") {
		t.Fatal("normalization mismatch")
	}
	var n int64 = maxSafeCents
	if safeAdd(&n, 1) == nil {
		t.Fatal("unsafe sum accepted")
	}
}

func TestTabSnapshotAccountingAndIsolation(t *testing.T) {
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
	t.Cleanup(pool.Close)
	var owner, foreign, tab, group string
	for _, p := range []*string{&owner, &foreign} {
		if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(p); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM tabs WHERE owner_user_id=$1`, owner)
		_, _ = pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id IN ($1,$2)`, owner, foreign)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1,$2)`, owner, foreign)
	})
	if err = pool.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES($1,'Accounting') RETURNING id::text`, owner).Scan(&tab); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO tab_people(tab_id,name,sort_order) VALUES($1,'Alex',0) RETURNING id::text`, tab).Scan(&group); err != nil {
		t.Fatal(err)
	}
	bills := make([]string, 4)
	persons := make([]string, 4)
	for i := range bills {
		if err = pool.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id,title,total_paid_cents) VALUES($1,'Bill',$2) RETURNING id::text`, owner, []any{int64(100), nil, int64(0), int64(30)}[i]).Scan(&bills[i]); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO tab_bills(tab_id,bill_id,sort_order) VALUES($1,$2,$3)`, tab, bills[i], i); err != nil {
			t.Fatal(err)
		}
		if err = pool.QueryRow(ctx, `INSERT INTO people(session_id,name,sort_order) VALUES($1,'Alex',0) RETURNING id::text`, bills[i]).Scan(&persons[i]); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id) VALUES($1,$2,$3,$4)`, tab, bills[i], persons[i], group); err != nil {
			t.Fatal(err)
		}
	}
	for i, price := range []int64{100, 33, 40, 0} {
		var dish string
		if err = pool.QueryRow(ctx, `INSERT INTO dishes(session_id,name,unit_price_cents) VALUES($1,'item',$2) RETURNING id::text`, bills[i], price).Scan(&dish); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO portions(dish_id,person_id,shares) VALUES($1,$2,1)`, dish, persons[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(ctx, `INSERT INTO dishes(session_id,name,unit_price_cents) VALUES($1,'discount',-50)`, bills[0]); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	first, err := tabSnapshot(ctx, tx, tab, owner, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Totals.Subtotal != 123 || first.Totals.Known != 130 || first.Totals.Allocated != 200 || first.Totals.Gap != -70 || first.Totals.Unassigned != 1 || first.Totals.Missing != 1 || first.Totals.Complete {
		t.Fatalf("accounting = %+v", first.Totals)
	}
	if first.Bills[0].Gap != -100 || first.Bills[3].Gap != 30 || first.Bills[1].Allocated != 0 {
		t.Fatalf("bill amounts: %+v", first.Bills)
	}
	if _, err = pool.Exec(ctx, `UPDATE bill_sessions SET total_paid_cents=200 WHERE id=$1`, bills[0]); err != nil {
		t.Fatal(err)
	}
	again, err := tabSnapshot(ctx, tx, tab, owner, "")
	if err != nil {
		t.Fatal(err)
	}
	if again.Totals.Allocated != first.Totals.Allocated || again.Revision != first.Revision {
		t.Fatal("snapshot changed within repeatable read")
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err = pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := tabSnapshot(ctx, tx, tab, owner, "")
	_ = tx.Rollback(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Totals.Allocated != 400 || fresh.Revision != first.Revision {
		t.Fatal("amount edits should refresh without revision conflict")
	}
	// Test containment independently of the mapping primary key.
	if _, err = pool.Exec(ctx, `DELETE FROM tab_person_mappings WHERE tab_id=$1 AND person_id=$2`, tab, persons[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id) VALUES($1,$2,$3,$4)`, tab, bills[1], persons[0], group); err == nil {
		t.Fatal("cross-bill mapping accepted")
	}
	var otherTab, otherGroup string
	if err = pool.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES($1,'Other') RETURNING id::text`, owner).Scan(&otherTab); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO tab_people(tab_id,name,sort_order) VALUES($1,'Other',0) RETURNING id::text`, otherTab).Scan(&otherGroup); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id) VALUES($1,$2,$3,$4)`, tab, bills[0], persons[0], otherGroup); err == nil {
		t.Fatal("cross-tab canonical person accepted")
	}
	if _, err = pool.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id) VALUES($1,$2,$3,$4)`, tab, bills[0], persons[0], group); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES(NULL,'invalid')`); err == nil {
		t.Fatal("null owner accepted")
	}
	if _, err = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, owner); err == nil {
		t.Fatal("owner deletion cascaded tabs")
	}
	if _, err = pool.Exec(ctx, `UPDATE bill_sessions SET owner_user_id=$2 WHERE id=$1`, bills[0], foreign); err != nil {
		t.Fatal(err)
	}
	tx, err = pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := tabSnapshot(ctx, tx, tab, "", "")
	_ = tx.Rollback(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Bills) != 3 || filtered.Totals.Allocated != 0 {
		t.Fatal("foreign bill exposed in public snapshot")
	}
}

func TestTabPublicInvalidTokenThrottling(t *testing.T) {
	dbURL, redisURL := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_REDIS_URL")
	if dbURL == "" || redisURL == "" {
		t.Skip("set disposable TEST_DATABASE_URL and TEST_REDIS_URL")
	}
	if err := db.Migrate(dbURL); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	limiter, err := ratelimit.New(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	if err = limiter.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{RateLimitsEnabled: true, AnonAccountsEnabled: true, AnonIdentityTransport: "cookie", AnonSessionCookieName: "anon", AnonSessionTTLDays: 30}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(&Server{Pool: pool, Cfg: cfg, Auth: manager, RL: limiter})
	host := "tabs-test-" + uuid.NewString()
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Del(ctx, "rl:global:"+host, "rl:bad_view_token:"+host).Err(); _ = client.Close() })
	for i := 0; i < 31; i++ {
		req := httptest.NewRequest("GET", "/api/tab-view/tv_bad", nil)
		req.RemoteAddr = host + ":1234"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		want := 404
		if i == 30 {
			want = 429
		}
		if rec.Code != want || rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("request %d: status=%d headers=%v", i, rec.Code, rec.Header())
		}
	}
}

func TestTabOwnershipWritesSerializeWithMerge(t *testing.T) {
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
	t.Cleanup(pool.Close)
	cfg := &config.Config{AnonIdentityTransport: "header", AnonSessionHeaderName: "X-Session", SessionTouchMinIntervalHr: 24}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(&Server{Pool: pool, Cfg: cfg, Auth: manager})
	for _, operation := range []string{"create", "membership"} {
		t.Run(operation, func(t *testing.T) {
			var source, target, tab string
			for _, p := range []*string{&source, &target} {
				if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(p); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() {
				_, _ = pool.Exec(ctx, `DELETE FROM tabs WHERE owner_user_id IN ($1,$2)`, source, target)
				_, _ = pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id IN ($1,$2)`, source, target)
				_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1,$2)`, source, target)
			})
			bills := make([]string, 2)
			for i := range bills {
				if err := pool.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id) VALUES($1) RETURNING id::text`, source).Scan(&bills[i]); err != nil {
					t.Fatal(err)
				}
			}
			token := "race-" + source
			hash := sha256.Sum256([]byte(token))
			if _, err := pool.Exec(ctx, `INSERT INTO sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 day')`, source, hash[:]); err != nil {
				t.Fatal(err)
			}
			method, path := "POST", "/api/tabs"
			body := map[string]any{"title": "Race", "billIds": bills}
			if operation == "membership" {
				if err := pool.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES($1,'Existing') RETURNING id::text`, source).Scan(&tab); err != nil {
					t.Fatal(err)
				}
				tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
				if err != nil {
					t.Fatal(err)
				}
				d, err := tabSnapshot(ctx, tx, tab, source, "")
				_ = tx.Rollback(ctx)
				if err != nil {
					t.Fatal(err)
				}
				method, path = "PATCH", "/api/tabs/"+tab
				body = map[string]any{"revision": d.Revision, "billIds": bills}
			}
			merge, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer merge.Rollback(ctx)
			if _, err = merge.Exec(ctx, `SELECT id FROM users WHERE id IN ($1,$2) ORDER BY id FOR UPDATE`, source, target); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(method, path, bytes.NewReader(raw))
			req.Header.Set("X-Session", token)
			req.Header.Set("X-Requested-With", "test")
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { rec := httptest.NewRecorder(); router.ServeHTTP(rec, req); done <- rec }()
			select {
			case rec := <-done:
				t.Fatalf("write did not wait for owner lock: %d %s", rec.Code, rec.Body.String())
			case <-time.After(100 * time.Millisecond):
			}
			if _, err = merge.Exec(ctx, `UPDATE bill_sessions SET owner_user_id=$2 WHERE owner_user_id=$1`, source, target); err != nil {
				t.Fatal(err)
			}
			if _, err = merge.Exec(ctx, `UPDATE tabs SET owner_user_id=$2 WHERE owner_user_id=$1`, source, target); err != nil {
				t.Fatal(err)
			}
			if _, err = merge.Exec(ctx, `DELETE FROM users WHERE id=$1`, source); err != nil {
				t.Fatal(err)
			}
			if err = merge.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case rec := <-done:
				if rec.Code != 400 && rec.Code != 401 && rec.Code != 404 && rec.Code != 409 {
					t.Fatalf("unexpected post-merge write: %d %s", rec.Code, rec.Body.String())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("write remained blocked")
			}
			var bad int
			if err = pool.QueryRow(ctx, `SELECT count(*) FROM tab_bills tb JOIN tabs t ON t.id=tb.tab_id JOIN bill_sessions b ON b.id=tb.bill_id WHERE t.owner_user_id IN ($1,$2) AND t.owner_user_id<>b.owner_user_id`, source, target).Scan(&bad); err != nil {
				t.Fatal(err)
			}
			if bad != 0 {
				t.Fatalf("merge stranded %d cross-owner memberships", bad)
			}
		})
	}
}
