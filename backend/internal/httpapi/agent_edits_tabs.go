package httpapi

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

type editTabBase struct {
	TabID    string `json:"tabId"`
	Revision string `json:"revision"`
}
type editGroup struct {
	ID      *string `json:"id"`
	Name    string  `json:"name"`
	Members []struct {
		ID           string  `json:"personId"`
		ExpectedName *string `json:"expectedName"`
	} `json:"members"`
}

func agentTab(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte) (any, error) {
	var base editTabBase
	var title, notes *string
	var add, remove []string
	var groups []editGroup
	switch op {
	case "get_tab":
		var in struct {
			TabID  string `json:"tabId"`
			BillID string `json:"billId"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		id, err := receiptTab(a, in.TabID)
		if err != nil {
			return nil, err
		}
		if !editUUID(id) || in.BillID != "" && !editUUID(in.BillID) {
			return nil, errInvalidEdit
		}
		return editTabSummary(ctx, tx, id, a.OwnerID, in.BillID)
	case "create_tab":
		var in struct {
			Title string   `json:"title"`
			IDs   []string `json:"billIds"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		in.Title = strings.TrimSpace(in.Title)
		if !validTabString(in.Title, 100) || !tabIDs(in.IDs, 1) {
			return nil, errInvalidEdit
		}
		if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, a.OwnerID); err != nil {
			return nil, err
		}
		if err := ownedBills(ctx, tx, a.OwnerID, in.IDs); err != nil {
			return nil, err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES($1,$2) RETURNING id::text`, a.OwnerID, in.Title).Scan(&id); err != nil {
			return nil, err
		}
		if err := replaceTabBills(ctx, tx, id, in.IDs); err != nil {
			return nil, err
		}
		return editTabSummary(ctx, tx, id, a.OwnerID, "")
	case "update_tab":
		var in struct {
			editTabBase
			Title *string `json:"title"`
			Notes *string `json:"notes"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		base, title = in.editTabBase, in.Title
		if title != nil {
			*title = strings.TrimSpace(*title)
			if !validTabString(*title, 100) {
				return nil, errInvalidEdit
			}
		}
		var ok bool
		notes, ok = normalizeNotes(in.Notes)
		if !ok || notes != nil && strings.ContainsRune(*notes, 0) || notes == nil && title == nil {
			return nil, errInvalidEdit
		}
	case "update_tab_bills":
		var in struct {
			editTabBase
			Add    []string `json:"addBillIds"`
			Remove []string `json:"removeBillIds"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		base, add, remove = in.editTabBase, in.Add, in.Remove
		if len(add)+len(remove) == 0 || len(add) > 50 || len(remove) > 50 {
			return nil, errInvalidEdit
		}
	case "match_people":
		var in struct {
			editTabBase
			Groups []editGroup `json:"groups"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		base, groups = in.editTabBase, in.Groups
		if len(groups) == 0 {
			return nil, errInvalidEdit
		}
	default:
		return nil, pgx.ErrNoRows
	}
	id, err := receiptTab(a, base.TabID)
	if err != nil {
		return nil, err
	}
	if !editUUID(id) || base.Revision == "" {
		return nil, errInvalidEdit
	}
	if err = lockTab(ctx, tx, id, a.OwnerID); err != nil {
		return nil, err
	}
	d, err := tabSnapshot(ctx, tx, id, a.OwnerID, "")
	if err != nil {
		return nil, err
	}
	if d.Revision != base.Revision {
		return nil, errTabConflict
	}
	var moves []mappingMove
	switch op {
	case "update_tab_bills":
		err = changeMemberships(ctx, tx, a.OwnerID, d, add, remove)
	case "match_people":
		moves, err = matchTabPeople(ctx, tx, d, groups)
	}
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE tabs SET title=COALESCE($2,title),notes=CASE WHEN $3::text IS NULL THEN notes ELSE NULLIF($3,'') END,version=version+1,updated_at=now() WHERE id=$1`, id, title, notes)
	if err != nil {
		return nil, err
	}
	out, err := editTabSummary(ctx, tx, id, a.OwnerID, "")
	if err == nil && moves != nil {
		out["changedMappings"] = moves
	}
	return out, err
}

func changeMemberships(ctx context.Context, tx pgx.Tx, owner string, d *tabDetail, add, remove []string) error {
	current := map[string]bool{}
	for _, b := range d.Bills {
		current[b.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range remove {
		if !editUUID(id) || seen[id] {
			return errInvalidEdit
		}
		if !current[id] {
			return pgx.ErrNoRows
		}
		seen[id] = true
	}
	ids := []string{}
	for _, b := range d.Bills {
		if !seen[b.ID] {
			ids = append(ids, b.ID)
		}
	}
	for _, id := range add {
		if !editUUID(id) || seen[id] {
			return errInvalidEdit
		}
		if current[id] {
			return agentError(409, "already_member", "This bill already belongs to the Tab.")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) > 50 {
		return errFullTab
	}
	if err := ownedBills(ctx, tx, owner, add); err != nil {
		return err
	}
	return replaceTabBills(ctx, tx, d.ID, ids)
}

type mappingMove struct {
	PersonID string  `json:"personId"`
	Previous *string `json:"previousTabPersonId"`
	Target   string  `json:"tabPersonId"`
}

func matchTabPeople(ctx context.Context, tx pgx.Tx, d *tabDetail, groups []editGroup) ([]mappingMove, error) {
	source := map[string]tabBillPerson{}
	for _, p := range d.BillPeople {
		source[p.ID] = p
	}
	names := map[string]string{}
	for _, p := range d.People {
		names[p.ID] = p.Name
	}
	targets := map[string]bool{}
	touched := map[string]bool{}
	moves := []mappingMove{}
	for _, g := range groups {
		name := strings.TrimSpace(g.Name)
		if g.Members == nil || !validTabString(name, 50) {
			return nil, errInvalidEdit
		}
		var target string
		if g.ID != nil {
			target = *g.ID
			if !editUUID(target) || targets[target] {
				return nil, errInvalidEdit
			}
			prev, ok := names[target]
			if !ok {
				return nil, pgx.ErrNoRows
			}
			if prev == name && len(g.Members) == 0 {
				return nil, errInvalidEdit
			}
			targets[target] = true
			if _, err := tx.Exec(ctx, `UPDATE tab_people SET name=$3 WHERE tab_id=$1 AND id=$2`, d.ID, target, name); err != nil {
				return nil, err
			}
		} else {
			if len(g.Members) == 0 {
				return nil, errInvalidEdit
			}
			err := tx.QueryRow(ctx, `INSERT INTO tab_people(tab_id,name,sort_order) SELECT $1,$2,COALESCE(max(sort_order),-1)+1 FROM tab_people WHERE tab_id=$1 RETURNING id::text`, d.ID, name).Scan(&target)
			if err != nil {
				return nil, err
			}
		}
		for _, m := range g.Members {
			if !editUUID(m.ID) || m.ExpectedName == nil || touched[m.ID] {
				return nil, errInvalidEdit
			}
			touched[m.ID] = true
			p, ok := source[m.ID]
			if !ok {
				return nil, pgx.ErrNoRows
			}
			if p.Name != *m.ExpectedName {
				return nil, agentError(409, "stale_name", "Reload the Tab and check the current names.")
			}
			if p.TabPersonID != nil && *p.TabPersonID == target {
				continue
			}
			_, err := tx.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id)
 VALUES($1,$2,$3,$4) ON CONFLICT(tab_id,person_id) DO UPDATE SET tab_person_id=$4`, d.ID, p.BillID, p.ID, target)
			if err != nil {
				return nil, err
			}
			moves = append(moves, mappingMove{p.ID, p.TabPersonID, target})
		}
	}
	// Reject a move that would strand a payer or a payment on an empty
	// group. Match the full-roster browser editor.
	financial := d.financialPeople()
	for _, m := range moves {
		prev := m.Previous
		if prev == nil {
			continue
		}
		if financial[*prev] {
			var populated bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM tab_person_mappings WHERE tab_id=$1 AND tab_person_id=$2)`, d.ID, *prev).Scan(&populated); err != nil {
				return nil, err
			}
			if !populated {
				return nil, agentError(409, "person_in_use", "The owner must resolve this person's payer or payment records before merging.")
			}
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tab_people WHERE tab_id=$1 AND id=$2 AND NOT EXISTS(SELECT FROM tab_person_mappings WHERE tab_id=$1 AND tab_person_id=$2)`, d.ID, *prev); err != nil {
			return nil, err
		}
	}
	return moves, nil
}

func editTabSummary(ctx context.Context, tx pgx.Tx, id, owner, filter string) (map[string]any, error) {
	d, err := tabSnapshot(ctx, tx, id, owner, "")
	if err != nil {
		return nil, err
	}
	bills := []tabBill{}
	tasks := []map[string]any{}
	for _, b := range d.Bills {
		if filter != "" && b.ID != filter {
			continue
		}
		bills = append(bills, b)
		actions := billTasks(b.Missing, b.TotalSource, b.ItemsNeedReview, b.TotalNeedsReview, b.Unassigned, b.Gap)
		if b.PeopleCount == 0 {
			actions = append(actions, "add_people")
		}
		if b.DishCount == 0 {
			actions = append(actions, "add_dishes")
		}
		for _, action := range actions {
			tasks = append(tasks, map[string]any{"billId": b.ID, "action": action})
		}
	}
	if filter != "" && len(bills) == 0 {
		return nil, pgx.ErrNoRows
	}
	sources, pending := []tabBillPerson{}, []tabBillPerson{}
	visible := map[string]bool{}
	for _, p := range d.BillPeople {
		if filter != "" && p.BillID != filter {
			continue
		}
		sources = append(sources, p)
		visible[p.ID] = true
		if p.TabPersonID == nil {
			pending = append(pending, p)
		}
	}
	if len(pending) > 0 {
		tasks = append(tasks, map[string]any{"action": "match_people"})
	}
	suggestions := []tabSuggestion{}
	for _, s := range d.Suggestions {
		members := []string{}
		for _, p := range s.PersonIDs {
			if visible[p] {
				members = append(members, p)
			}
		}
		if len(members) > 0 {
			suggestions = append(suggestions, tabSuggestion{s.Name, members})
		}
	}
	// Keep all canonical people available as targets, even if none of their
	// current contributions come from the selected bill.
	if filter != "" {
		for i, p := range d.People {
			contributions := []tabContribution{}
			for _, c := range p.Contributions {
				if c.BillID == filter {
					contributions = append(contributions, c)
				}
			}
			d.People[i].Contributions = contributions
		}
	}
	return map[string]any{
		"tabId": d.ID, "title": d.Title, "notes": d.Notes, "revision": d.Revision, "currency": "USD",
		"bills": bills, "people": d.People, "billPeople": sources, "pendingPeople": pending, "suggestedPeople": suggestions,
		"tasks": tasks, "totalsScope": "whole_tab", "totals": d.Totals, "provisional": !d.Totals.Complete,
	}, nil
}
