package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/store"
)

func TestAgentEditWorkflow(t *testing.T) {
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
	t.Cleanup(pool.Close)
	s := &Server{Pool: pool, Store: store.New(pool), Cfg: &config.Config{AgentEnabled: true, PublicBaseURL: "https://app.test"}}
	r := chi.NewRouter()
	s.agentRoutes(r)
	var owner string
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM tabs WHERE owner_user_id=$1`, owner)
	type obj = map[string]any
	call := func(auth, op string, in obj, want int) obj {
		t.Helper()
		if agentOperations[op].write && in["dryRun"] != true && in["requestId"] == nil {
			in["requestId"] = uuid.NewString()
		}
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "https://app.test/api/agent/v1/"+op, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s status %d want %d: %s", op, w.Code, want, w.Body.String())
		}
		var out obj
		if err = json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	account := func() string {
		tok, raw, err := s.Store.CreateAgentToken(ctx, owner, "Test", "manage", true, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			pool.Exec(ctx, `DELETE FROM agent_requests WHERE binding=$1`, agentBinding(tok.ID))
			pool.Exec(ctx, `DELETE FROM agent_delete_previews WHERE binding=$1`, agentBinding(tok.ID))
		})
		account := call(raw, "open_account", obj{"includeGuide": true}, 200)
		if account["guide"] != s.agentInstructions() {
			t.Fatal("missing owner guide")
		}
		return account["accountRef"].(string)
	}
	auth := account()
	private := call(auth, "create_bill", obj{"title": "Lunch", "notes": "owner note", "people": obj{"add": []obj{{"key": "p", "name": "Jo"}}}}, 201)
	privateID := private["billId"]
	foreignPerson := private["createdIds"].(obj)["p"]
	tab := call(auth, "create_tab", obj{"title": "Weekend", "billIds": []any{privateID}}, 201)
	tabID := tab["tabId"]
	token := "te_" + base64.RawURLEncoding.EncodeToString([]byte(strings.ReplaceAll(uuid.NewString(), "-", "")))
	defer pool.Exec(ctx, `DELETE FROM agent_requests WHERE binding=$1`, agentBinding(token))
	if _, err := pool.Exec(ctx, `UPDATE tabs SET edit_token=$2 WHERE id=$1`, tabID, token); err != nil {
		t.Fatal(err)
	}
	opened := call("", "open_tab", obj{"editUrl": "https://app.test/edit/" + token, "includeGuide": true}, 200)
	if opened["guide"] != s.agentInstructions() {
		t.Fatal("missing guest guide")
	}
	guest := opened["tabRef"].(string)
	privateView := call(guest, "get_bill", obj{"billId": privateID}, 200)
	if _, exists := privateView["notes"]; exists {
		t.Fatal("guest saw bill notes")
	}
	create := obj{
		"restaurantName": "Diner", "billDate": "2026-04-19", "totalPaidCents": 2400,
		"people":      obj{"add": []obj{{"key": "jo", "name": "Jo"}, {"key": "sam", "name": "Sam"}}},
		"dishes":      obj{"add": []obj{{"key": "coffee", "name": "Coffee", "unitPriceCents": 400}, {"key": "pizza", "name": "Pizza", "unitPriceCents": 1600}}},
		"assignments": []obj{{"dishKey": "coffee", "shares": []obj{{"personKey": "sam", "weight": 1}}}, {"dishKey": "pizza", "shares": []obj{{"personKey": "sam", "weight": 1}, {"personKey": "jo", "weight": 1}}}},
	}
	bill := call(guest, "create_bill", create, 201)
	billID, rev, ids := bill["billId"], bill["billRevision"], bill["createdIds"].(obj)
	amounts := bill["breakdown"].(obj)["people"].([]any)
	if bill["readyToShare"] != true || amounts[0].(obj)["owedCents"] != 960.0 || amounts[1].(obj)["owedCents"] != 1440.0 {
		t.Fatal(bill)
	}
	if replay := call(guest, "create_bill", create, 201); replay["billId"] != billID {
		t.Fatal(replay)
	}
	call(guest, "edit_bill", obj{"billId": billID, "billRevision": rev, "totalPaidCents": 1, "assignments": []obj{{"dishId": ids["pizza"], "shares": []obj{{"personId": foreignPerson, "weight": 1}}}}}, 404)
	call(guest, "edit_bill", obj{"billId": billID, "billRevision": rev, "assignments": []obj{{"dishId": ids["pizza"], "shares": []obj{{"personId": ids["jo"], "weight": 1.001}}}}}, 400)
	preview := call(guest, "edit_bill", obj{"billId": billID, "billRevision": rev, "dryRun": true, "people": obj{"remove": []any{ids["sam"]}}}, 200)
	if len(preview["affectedAssignments"].([]any)) != 2 {
		t.Fatal(preview)
	}
	current := call(guest, "get_bill", obj{"billId": billID}, 200)
	if current["billRevision"] != rev || current["totalPaidCents"] != 2400.0 || len(current["portions"].([]any)) != 3 {
		t.Fatal("preview or rejected edit persisted", current)
	}
	fresh := call(guest, "get_tab", obj{}, 200)
	edit := call(guest, "edit_bill", obj{"billId": billID, "billRevision": rev, "people": obj{"update": []obj{{"id": ids["jo"], "name": "Joann"}}}}, 200)
	call(guest, "edit_bill", obj{"billId": billID, "billRevision": rev, "totalPaidCents": 0}, 409)
	if edit["billRevision"] == rev {
		t.Fatal("rename did not advance bill revision")
	}
	match := func(name string, want int) obj {
		t.Helper()
		return call(guest, "match_people", obj{"revision": fresh["revision"], "groups": []obj{{"name": "Jo", "members": []obj{{"personId": ids["jo"], "expectedName": name}, {"personId": foreignPerson, "expectedName": "Jo"}}}}}, want)
	}
	match("Jo", 409)
	resolved := match("Joann", 200)
	if len(resolved["pendingPeople"].([]any)) != 1 || len(resolved["changedMappings"].([]any)) != 2 {
		t.Fatal(resolved)
	}
	filter := call(guest, "get_tab", obj{"billId": privateID}, 200)
	if len(filter["bills"].([]any)) != 1 || filter["totals"].(obj)["knownTotalPaidCents"] != 2400.0 {
		t.Fatal(filter)
	}
	updated := call(guest, "update_tab", obj{"revision": resolved["revision"], "notes": "Visible"}, 200)
	if updated["title"] != "Weekend" || updated["notes"] != "Visible" {
		t.Fatal(updated)
	}
	move := call(guest, "match_people", obj{"revision": updated["revision"], "groups": []obj{{"name": "Separate", "members": []obj{{"personId": ids["jo"], "expectedName": "Joann"}}}}}, 200)
	if len(move["people"].([]any)) != 2 || len(move["pendingPeople"].([]any)) != 1 {
		t.Fatal(move)
	}
	group := resolved["people"].([]any)[0].(obj)["id"]
	updated = call(guest, "match_people", obj{"revision": move["revision"], "groups": []obj{{"id": group, "name": "Jo", "members": []obj{{"personId": ids["jo"], "expectedName": "Joann"}}}}}, 200)
	if len(updated["people"].([]any)) != 1 {
		t.Fatal("move left an empty group", updated)
	}
	page := call(auth, "list_bills", obj{"limit": 1}, 200)
	if len(page["bills"].([]any)) != 1 || page["nextCursor"] == nil {
		t.Fatal(page)
	}
	next := call(auth, "list_bills", obj{"cursor": page["nextCursor"]}, 200)
	if rows := next["bills"].([]any); len(rows) != 1 || rows[0].(obj)["billId"] == page["bills"].([]any)[0].(obj)["billId"] {
		t.Fatal("pagination repeated or lost a bill")
	}
	matches := call(auth, "list_bills", obj{"query": "diner", "from": "2026-01-01", "to": "2026-12-01", "tabId": tabID, "hasReceipt": false}, 200)
	if len(matches["bills"].([]any)) != 1 {
		t.Fatal(matches)
	}
	found := call(auth, "list_tabs", obj{"query": "week"}, 200)
	if rows := found["tabs"].([]any); len(rows) != 1 || rows[0].(obj)["tabId"] != tabID {
		t.Fatal("Tab search did not find Weekend")
	}
	deletion := call(auth, "delete_bill", obj{"billId": billID, "dryRun": true}, 200)
	changed := call(auth, "update_tab_bills", obj{"tabId": tabID, "revision": updated["revision"], "removeBillIds": []any{billID}}, 200)
	call(guest, "get_bill", obj{"billId": billID}, 404)
	call(auth, "delete_bill", obj{"billId": billID, "previewId": deletion["previewId"]}, 409)
	call(auth, "update_tab_bills", obj{"tabId": tabID, "revision": changed["revision"], "addBillIds": []any{billID}}, 200)
	path := owner + "/agent-test.jpg"
	defer pool.Exec(ctx, `DELETE FROM receipt_deletion_queue WHERE path=$1`, path)
	if err = s.Store.SetReceiptImagePath(ctx, billID.(string), owner, path); err != nil {
		t.Fatal(err)
	}
	deletion = call(auth, "delete_bill", obj{"billId": billID, "dryRun": true}, 200)
	if len(deletion["tabIds"].([]any)) != 1 {
		t.Fatal(deletion)
	}
	confirm := obj{"billId": billID, "previewId": deletion["previewId"]}
	call(account(), "delete_bill", confirm, 409)
	call(auth, "delete_bill", confirm, 200)
	call(auth, "delete_bill", confirm, 200)
	var queued bool
	if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM receipt_deletion_queue WHERE path=$1)`, path).Scan(&queued); err != nil || !queued {
		t.Fatal("receipt not queued", err)
	}
	autofilled := call(guest, "create_bill", obj{"title": "Breakfast"}, 201)
	if rows := autofilled["people"].([]any); len(rows) != 1 || rows[0].(obj)["name"] != "Jo" || rows[0].(obj)["id"] == foreignPerson {
		t.Fatal("expected a fresh copy of the confirmed participant", autofilled)
	}
	explicit := call(auth, "create_bill", obj{"tabId": tabID, "people": obj{"add": []obj{{"key": "a", "name": "Ana"}}}}, 201)
	if rows := explicit["people"].([]any); len(rows) != 1 || rows[0].(obj)["name"] != "Ana" {
		t.Fatal("explicit people should override autofill", explicit)
	}
	tabPreview := call(auth, "delete_tab", obj{"tabId": tabID, "dryRun": true}, 200)
	call(auth, "delete_tab", obj{"tabId": tabID, "previewId": tabPreview["previewId"]}, 200)
	call(auth, "get_bill", obj{"billId": privateID}, 200)
}
