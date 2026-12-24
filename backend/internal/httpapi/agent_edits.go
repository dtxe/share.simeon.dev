package httpapi

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"share/backend/internal/split"
	"share/backend/internal/store"
)

var errInvalidEdit = agentError(400, "invalid_edit", "Check field values, IDs and client keys.")
var errFullTab = agentError(409, "tab_full", "This Tab holds at most 50 bills.")

func editUUID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s
}

func editDate(s *string) (*time.Time, error) {
	if s == nil {
		return nil, nil
	}
	t, err := time.Parse(time.DateOnly, *s)
	if err != nil || t.Year() == 0 {
		return nil, errInvalidEdit
	}
	return &t, nil
}

func (s *Server) agentEdit(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte) (any, error) {
	scanEnabled := s.Extractor != nil && s.Cfg.LLMAPIKey != ""
	switch op {
	case "get_bill":
		var req struct {
			BillID string `json:"billId"`
			TabID  string `json:"tabId"`
		}
		if err := agentDecode(body, &req); err != nil {
			return nil, err
		}
		if !editUUID(req.BillID) {
			return nil, errInvalidEdit
		}
		tab, err := receiptTab(a, req.TabID)
		if err != nil {
			return nil, err
		}
		if err = checkDestination(ctx, tx, a, tab, req.BillID); err != nil {
			return nil, err
		}
		return agentBillData(ctx, tx, a, req.BillID, scanEnabled)
	case "edit_bill", "create_bill":
		return agentChangeBill(ctx, tx, a, op, body, scanEnabled)
	case "list_tabs", "list_bills":
		return agentList(ctx, tx, a, op, body, scanEnabled)
	case "delete_bill", "delete_tab":
		return agentDelete(ctx, tx, a, op, body)
	default:
		return agentTab(ctx, tx, a, op, body)
	}
}

// The caller has checked the destination under lock. Never append an existing
// private bill here. A reserved ID that is already in use fails the insert.
func insertAgentBill(ctx context.Context, tx pgx.Tx, a agentAccess, tab, bill string, prefill bool) error {
	if _, err := tx.Exec(ctx, `INSERT INTO bill_sessions(id,owner_user_id) VALUES($1,$2)`, bill, a.OwnerID); err != nil {
		return err
	}
	if tab == "" {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO tab_bills(tab_id,bill_id,sort_order)
 SELECT $1,$2,COALESCE(max(sort_order),-1)+1 FROM tab_bills WHERE tab_id=$1 HAVING count(*)<50`, tab, bill)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errFullTab
	}
	if prefill {
		if err := seedTabBillPeople(ctx, tx, tab, bill); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE tabs SET version=version+1,updated_at=now() WHERE id=$1`, tab)
	return err
}

type editPerson struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type editDish struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	UnitPriceCents int64   `json:"unitPriceCents"`
	Quantity       float64 `json:"quantity"`
	Source         string  `json:"source"`
}

func editRows[T any](ctx context.Context, tx pgx.Tx, query string, id string) ([]T, error) {
	rows, err := tx.Query(ctx, query, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

const agentPortionsQuery = `SELECT p.dish_id::text,p.person_id::text,p.shares::float8 FROM portions p JOIN dishes d ON d.id=p.dish_id WHERE d.session_id=$1 ORDER BY dish_id,person_id`

// The caller holds the parent lock or a repeatable-read snapshot. Project
// only editor fields. In particular, never serialize a session or scan row.
func agentBillData(ctx context.Context, tx pgx.Tx, a agentAccess, id string, scanEnabled bool) (map[string]any, error) {
	var title, merchant, date, notes *string
	var revision, kind, source, scan string
	var created time.Time
	var total *int64
	var count int
	var itemsReview, totalReview, photo, currencyReview, active bool
	err := tx.QueryRow(ctx, `SELECT title,restaurant_name,bill_date::text,CASE WHEN $3::text IS NULL THEN notes END,
 bill_revision::text,receipt_kind,total_source,items_need_review,total_needs_review,total_paid_cents,
 receipt_image_path IS NOT NULL,extract_count,created_at,currency_review,
 EXISTS(SELECT FROM agent_receipt_scans WHERE bill_id=$1 AND state IN ('running','queued')),
 COALESCE((SELECT state FROM agent_receipt_scans WHERE bill_id=$1 AND binding=$4 AND bill_revision>=b.receipt_revision ORDER BY created_at DESC LIMIT 1),'none')
 FROM bill_sessions b WHERE id=$1 AND owner_user_id=$2 AND ($3::text IS NULL OR EXISTS(
 SELECT FROM tabs t JOIN tab_bills tb ON tb.tab_id=t.id WHERE tb.bill_id=b.id AND t.edit_token=$3 AND t.owner_user_id=b.owner_user_id))`,
		id, a.OwnerID, store.GuestToken(ctx), a.Binding).Scan(&title, &merchant, &date, &notes, &revision, &kind, &source, &itemsReview, &totalReview, &total, &photo, &count, &created, &currencyReview, &active, &scan)
	if err != nil {
		return nil, err
	}
	people, err := editRows[editPerson](ctx, tx, `SELECT id::text,name FROM people WHERE session_id=$1 ORDER BY sort_order,id`, id)
	if err != nil {
		return nil, err
	}
	dishes, err := editRows[editDish](ctx, tx, `SELECT id::text,name,unit_price_cents,quantity::float8,source FROM dishes WHERE session_id=$1 ORDER BY sort_order,id`, id)
	if err != nil {
		return nil, err
	}
	portions, err := editRows[store.Portion](ctx, tx, agentPortionsQuery, id)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(people))
	for i, p := range people {
		ids[i] = p.ID
	}
	lines := make([]split.Dish, len(dishes))
	for i, d := range dishes {
		lines[i] = split.Dish{ID: d.ID, UnitPriceCents: d.UnitPriceCents, Quantity: d.Quantity}
	}
	weights := make([]split.Portion, len(portions))
	for i, p := range portions {
		weights[i] = split.Portion{DishID: p.DishID, PersonID: p.PersonID, Shares: p.Shares}
	}
	paid := int64(0)
	if total != nil {
		paid = *total
	}
	result := split.Compute(lines, weights, ids, paid)
	gap := paid
	for _, p := range result.People {
		gap -= p.OwedCents
	}
	ready := result.ReadyToShare(total)
	tasks := billTasks(total == nil, source, itemsReview, totalReview, len(result.UnassignedDishIDs), gap)
	if len(people) == 0 {
		tasks = append(tasks, "add_people")
	}
	if len(dishes) == 0 {
		tasks = append(tasks, "add_dishes")
	}
	out := map[string]any{
		"billId": id, "billRevision": revision, "title": title, "restaurantName": merchant, "billDate": date, "createdAt": created,
		"totalPaidCents": total, "totalSource": source, "currency": "USD", "subtotalCents": result.SubtotalCents, "allocationGapCents": gap,
		"itemsNeedReview": itemsReview, "totalNeedsReview": totalReview, "hasReceipt": photo, "receiptKind": kind,
		"currencyReview": currencyReview,
		"canRescan":      scanEnabled && a.Access == "manage" && photo && kind == "photo" && count < maxExtractPerSession && !active && !currencyReview, "scanStatus": scan,
		"people": people, "dishes": dishes, "portions": portions, "breakdown": result, "tasks": tasks,
		"readyToShare": ready, "provisional": !ready || len(tasks) > 0,
	}
	if a.TabID == "" {
		out["notes"] = notes
	}
	return out, nil
}

func billTasks(missing bool, source string, itemsReview, totalReview bool, unassigned int, gap int64) []string {
	tasks := []string{}
	if missing {
		tasks = append(tasks, "enter_total")
	} else if totalReview || source == "derived" {
		tasks = append(tasks, "confirm_total")
	}
	if itemsReview {
		tasks = append(tasks, "review_items")
	}
	if unassigned > 0 {
		tasks = append(tasks, "assign_dishes")
	}
	if gap != 0 {
		tasks = append(tasks, "review_allocation_gap")
	}
	return tasks
}

type editRowsInput[Add, Update any] struct {
	Add    []Add    `json:"add"`
	Update []Update `json:"update"`
	Remove []string `json:"remove"`
}
type editPersonAdd struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}
type editDishAdd struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Price *int64 `json:"unitPriceCents"`
}
type editDishUpdate struct {
	ID    string  `json:"id"`
	Name  *string `json:"name"`
	Price *int64  `json:"unitPriceCents"`
}
type editShare struct {
	PersonID  string   `json:"personId"`
	PersonKey string   `json:"personKey"`
	Weight    *float64 `json:"weight"`
}
type editAssignment struct {
	DishID  string      `json:"dishId"`
	DishKey string      `json:"dishKey"`
	Shares  []editShare `json:"shares"`
}
type agentBillFields struct {
	Title       *string                                    `json:"title"`
	Merchant    *string                                    `json:"restaurantName"`
	Date        *string                                    `json:"billDate"`
	Total       *int64                                     `json:"totalPaidCents"`
	Notes       *string                                    `json:"notes"`
	TabID       string                                     `json:"tabId"`
	People      editRowsInput[editPersonAdd, editPerson]   `json:"people"`
	Dishes      editRowsInput[editDishAdd, editDishUpdate] `json:"dishes"`
	Assignments []editAssignment                           `json:"assignments"`
}

type agentBillEdit struct {
	agentBillFields
	BillID       string `json:"billId"`
	Revision     string `json:"billRevision"`
	ConfirmItems bool   `json:"confirmItems"`
	DryRun       bool   `json:"dryRun"`
}

func agentChangeBill(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte, scanEnabled bool) (any, error) {
	var req agentBillEdit
	if op == "create_bill" {
		if err := agentDecode(body, &req.agentBillFields); err != nil {
			return nil, err
		}
	} else {
		if err := agentDecode(body, &req); err != nil {
			return nil, err
		}
		if !editUUID(req.BillID) || req.Revision == "" {
			return nil, errInvalidEdit
		}
		ctx = store.WithBillRevision(ctx, req.Revision)
	}
	if req.Notes != nil && a.TabID != "" {
		return nil, agentError(403, "owner_only", "Only an owner can change bill notes.")
	}
	tab, err := receiptTab(a, req.TabID)
	if err != nil {
		return nil, err
	}
	if err = checkDestination(ctx, tx, a, tab, req.BillID); err != nil {
		return nil, err
	}
	if op == "create_bill" {
		req.BillID = uuid.NewString()
		if err = insertAgentBill(ctx, tx, a, tab, req.BillID, req.People.Add == nil); err != nil {
			return nil, err
		}
	}
	// A preview runs the same validation, cascades and calculation as a real
	// edit, then rolls back the savepoint before the outer transaction commits.
	if req.DryRun {
		if tx, err = tx.Begin(ctx); err != nil {
			return nil, err
		}
		defer tx.Rollback(ctx)
	}
	editor, err := store.LockBill(ctx, tx, req.BillID, a.OwnerID)
	if err != nil {
		return nil, err
	}
	before, err := editRows[store.Portion](ctx, tx, agentPortionsQuery, req.BillID)
	if err != nil {
		return nil, err
	}
	ids, err := req.apply(ctx, editor)
	if errors.Is(err, store.ErrAssignment) {
		return nil, errInvalidEdit
	}
	if err != nil {
		return nil, err
	}
	result, err := agentBillData(ctx, tx, a, req.BillID, scanEnabled)
	if err != nil {
		return nil, err
	}
	result["createdIds"] = ids
	result["affectedAssignments"] = changedPortions(before, result["portions"].([]store.Portion))
	if req.DryRun {
		result["dryRun"] = true
		result["billRevision"] = req.Revision
	}
	return result, nil
}

func changedPortions(before, after []store.Portion) []store.Portion {
	// Include the previous values of replaced or cascaded portions. The
	// resulting vectors are already available in the returned bill.
	remaining := make(map[store.Portion]bool, len(after))
	for _, p := range after {
		remaining[p] = true
	}
	affected := []store.Portion{}
	for _, p := range before {
		if !remaining[p] {
			affected = append(affected, p)
		}
	}
	return affected
}

func validEditName(s string, max int) bool {
	return len(s) <= max && validTabString(strings.TrimSpace(s), max)
}
func validEditPrice(p *int64) bool { return p != nil && *p >= -10_000_000 && *p <= 10_000_000 }
func editRef(id, key string, created map[string]string) string {
	if id != "" && key == "" && editUUID(id) {
		return id
	}
	if id == "" && key != "" {
		return created[key]
	}
	return ""
}

func (r agentBillEdit) apply(ctx context.Context, b *store.BillEditor) (map[string]string, error) {
	date, err := editDate(r.Date)
	if err != nil {
		return nil, err
	}
	notes, ok := normalizeNotes(r.Notes)
	if !ok || notes != nil && strings.ContainsRune(*notes, 0) || r.Total != nil && (*r.Total < 0 || *r.Total > 500_000_000) ||
		r.Title != nil && (len(*r.Title) > 120 || strings.ContainsRune(*r.Title, 0)) || r.Merchant != nil && (len(*r.Merchant) > 120 || strings.ContainsRune(*r.Merchant, 0)) {
		return nil, errInvalidEdit
	}
	if len(r.People.Add) > 100 || len(r.Dishes.Add) > 100 {
		return nil, errInvalidEdit
	}
	if err = b.Patch(ctx, store.SessionPatch{Title: r.Title, Notes: notes, RestaurantName: r.Merchant, BillDate: date, TotalPaidCents: r.Total, ConfirmItems: r.ConfirmItems}); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	unique := func(id string) bool {
		if !editUUID(id) || seen[id] {
			return false
		}
		seen[id] = true
		return true
	}
	for _, id := range r.People.Remove {
		if !unique(id) {
			return nil, errInvalidEdit
		}
		if err = b.DeletePerson(ctx, id); err != nil {
			return nil, err
		}
	}
	for _, id := range r.Dishes.Remove {
		if !unique(id) {
			return nil, errInvalidEdit
		}
		if err = b.DeleteDish(ctx, id); err != nil {
			return nil, err
		}
	}
	for _, p := range r.People.Update {
		if !unique(p.ID) || !validEditName(p.Name, 50) {
			return nil, errInvalidEdit
		}
		if err = b.RenamePerson(ctx, p.ID, p.Name); err != nil {
			return nil, err
		}
	}
	for _, d := range r.Dishes.Update {
		if !unique(d.ID) || d.Name == nil && d.Price == nil || d.Name != nil && !validEditName(*d.Name, 100) || d.Price != nil && !validEditPrice(d.Price) {
			return nil, errInvalidEdit
		}
		if err = b.UpdateDish(ctx, d.ID, d.Name, d.Price, nil); err != nil {
			return nil, err
		}
	}
	created := map[string]string{}
	for _, p := range r.People.Add {
		if !validEditName(p.Name, 50) || !validEditName(p.Key, 100) || created[p.Key] != "" {
			return nil, errInvalidEdit
		}
		added, err := b.AddPerson(ctx, p.Name)
		if err != nil {
			return nil, err
		}
		created[p.Key] = added.ID
	}
	for _, d := range r.Dishes.Add {
		if !validEditName(d.Name, 100) || !validEditName(d.Key, 100) || created[d.Key] != "" || !validEditPrice(d.Price) {
			return nil, errInvalidEdit
		}
		added, err := b.AddDish(ctx, store.NewDish{Name: d.Name, UnitPriceCents: *d.Price})
		if err != nil {
			return nil, err
		}
		created[d.Key] = added.ID
	}
	if len(r.Dishes.Add)+len(r.Dishes.Remove) > 0 {
		if err = b.RefreshSubtotal(ctx); err != nil {
			return nil, err
		}
	}
	assignments := make([]store.Assignment, len(r.Assignments))
	for i, a := range r.Assignments {
		dish := editRef(a.DishID, a.DishKey, created)
		if dish == "" || a.Shares == nil {
			return nil, errInvalidEdit
		}
		shares := make([]store.Portion, len(a.Shares))
		for j, p := range a.Shares {
			person := editRef(p.PersonID, p.PersonKey, created)
			if person == "" || p.Weight == nil {
				return nil, errInvalidEdit
			}
			shares[j] = store.Portion{PersonID: person, Shares: *p.Weight}
		}
		assignments[i] = store.Assignment{DishID: dish, Shares: shares}
	}
	return created, b.ReplaceAssignments(ctx, assignments)
}
