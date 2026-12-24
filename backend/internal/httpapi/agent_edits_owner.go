package httpapi

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type agentDeleteInput struct {
	DryRun    bool   `json:"dryRun"`
	PreviewID string `json:"previewId"`
}

// Confirm against the same credential and the exact membership set. In
// particular, adding a bill to another Tab does not bump its bill revision.
func agentDelete(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte) (any, error) {
	var id, revision, title, key string
	var input agentDeleteInput
	memberships := []string{}
	if op == "delete_tab" {
		var in struct {
			agentDeleteInput
			TabID string `json:"tabId"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		id, input, key = in.TabID, in.agentDeleteInput, "tabId"
	} else {
		var in struct {
			agentDeleteInput
			BillID string `json:"billId"`
		}
		if err := agentDecode(body, &in); err != nil {
			return nil, err
		}
		id, input, key = in.BillID, in.agentDeleteInput, "billId"
	}
	if !editUUID(id) || (input.DryRun && input.PreviewID != "") || (!input.DryRun && !editUUID(input.PreviewID)) {
		return nil, agentError(400, "preview_required", "Request a deletion preview and confirm with its previewId.")
	}
	if key == "tabId" {
		if err := lockTab(ctx, tx, id, a.OwnerID); err != nil {
			return nil, err
		}
		d, err := tabSnapshot(ctx, tx, id, a.OwnerID, "")
		if err != nil {
			return nil, err
		}
		title, revision = d.Title, d.Revision
		for _, b := range d.Bills {
			memberships = append(memberships, b.ID)
		}
	} else {
		err := tx.QueryRow(ctx, `SELECT COALESCE(title,restaurant_name,''),bill_revision::text FROM bill_sessions WHERE id=$1 AND owner_user_id=$2 FOR UPDATE`, id, a.OwnerID).Scan(&title, &revision)
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT t.id::text FROM tabs t JOIN tab_bills m ON t.id=m.tab_id WHERE m.bill_id=$1 AND t.owner_user_id=$2 ORDER BY t.id FOR UPDATE OF m`, id, a.OwnerID)
		if err != nil {
			return nil, err
		}
		memberships, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
	}
	result := map[string]any{key: id}
	if input.DryRun {
		var preview string
		var expires time.Time
		err := tx.QueryRow(ctx, `INSERT INTO agent_delete_previews(binding,operation,target,revision,memberships)
 VALUES($1,$2,$3,$4,$5) RETURNING id::text,expires_at`, a.Binding, op, id, revision, memberships).Scan(&preview, &expires)
		if err != nil {
			return nil, err
		}
		result["dryRun"], result["previewId"], result["expiresAt"], result["title"] = true, preview, expires, title
		if op == "delete_tab" {
			result["revision"], result["billIds"] = revision, memberships
		} else {
			result["billRevision"], result["tabIds"] = revision, memberships
		}
		return result, nil
	}
	tag, err := tx.Exec(ctx, `DELETE FROM agent_delete_previews WHERE id=$1 AND binding=$2 AND operation=$3 AND target=$4 AND revision=$5 AND memberships=$6 AND expires_at>clock_timestamp()`, input.PreviewID, a.Binding, op, id, revision, memberships)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, agentError(409, "stale_preview", "Request a fresh deletion preview.")
	}
	if op == "delete_tab" {
		_, err = tx.Exec(ctx, `DELETE FROM tabs WHERE id=$1 AND owner_user_id=$2`, id, a.OwnerID)
	} else {
		_, err = tx.Exec(ctx, `WITH gone AS (DELETE FROM bill_sessions WHERE id=$1 AND owner_user_id=$2 RETURNING receipt_image_path)
 INSERT INTO receipt_deletion_queue(path) SELECT receipt_image_path FROM gone WHERE receipt_image_path IS NOT NULL ON CONFLICT(path) DO NOTHING`, id, a.OwnerID)
	}
	result["deleted"] = true
	return result, err
}

type agentListInput struct {
	Query  string `json:"query"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func agentList(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte, scanEnabled bool) (any, error) {
	var in struct {
		agentListInput
		From       *string `json:"from"`
		To         *string `json:"to"`
		HasReceipt *bool   `json:"hasReceipt"`
		TabID      string  `json:"tabId"`
	}
	table, key := "bill_sessions", "bills"
	if op == "list_tabs" {
		table, key = "tabs", "tabs"
		if err := agentDecode(body, &in.agentListInput); err != nil {
			return nil, err
		}
	} else if err := agentDecode(body, &in); err != nil {
		return nil, err
	}
	if in.Limit == 0 {
		in.Limit = 20
	}
	if in.Limit < 1 || in.Limit > 50 || len(in.Query) > 500 || strings.ContainsRune(in.Query, 0) || (in.Cursor != "" && !editUUID(in.Cursor)) || (in.TabID != "" && !editUUID(in.TabID)) {
		return nil, errInvalidEdit
	}
	from, err := editDate(in.From)
	if err != nil {
		return nil, err
	}
	to, err := editDate(in.To)
	if err != nil {
		return nil, err
	}
	if from != nil && to != nil && to.Before(*from) {
		return nil, errInvalidEdit
	}
	if in.TabID != "" {
		if err = tx.QueryRow(ctx, `SELECT id::text FROM tabs WHERE id=$1 AND owner_user_id=$2`, in.TabID, a.OwnerID).Scan(&in.TabID); err != nil {
			return nil, err
		}
	}
	// Page by immutable creation time and UUID. Editing a bill mid-search
	// cannot make it jump between pages.
	var cursorTime *time.Time
	if in.Cursor != "" {
		if err = tx.QueryRow(ctx, `SELECT created_at FROM `+table+` WHERE id=$1 AND owner_user_id=$2`, in.Cursor, a.OwnerID).Scan(&cursorTime); err != nil {
			return nil, err
		}
	}
	args := []any{a.OwnerID, strings.TrimSpace(in.Query), cursorTime, in.Cursor, in.Limit + 1}
	query := `SELECT id::text FROM ` + table + ` WHERE owner_user_id=$1 AND
 ($3::timestamptz IS NULL OR (created_at,id)<($3,NULLIF($4::text,'')::uuid)) AND
 (strpos(lower(COALESCE(title,'')),lower($2))>0`
	if op == "list_bills" {
		query += ` OR strpos(lower(COALESCE(restaurant_name,'')),lower($2))>0)
 AND ($6::date IS NULL OR bill_date>=$6) AND ($7::date IS NULL OR bill_date<=$7)
 AND ($8::boolean IS NULL OR (receipt_image_path IS NOT NULL)=$8)
 AND ($9::text='' OR EXISTS (SELECT FROM tab_bills WHERE bill_id=bill_sessions.id AND tab_id=NULLIF($9,'')::uuid))`
		args = append(args, from, to, in.HasReceipt, in.TabID)
	} else {
		query += ")"
	}
	rows, err := tx.Query(ctx, query+` ORDER BY created_at DESC,id DESC LIMIT $5`, args...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := map[string]any{"nextCursor": nil}
	if len(ids) > in.Limit {
		ids = ids[:in.Limit]
		out["nextCursor"] = ids[len(ids)-1]
	}
	results := []map[string]any{}
	for _, id := range ids {
		if op == "list_tabs" {
			d, err := tabSnapshot(ctx, tx, id, a.OwnerID, "")
			if err != nil {
				return nil, err
			}
			results = append(results, map[string]any{"tabId": d.ID, "title": d.Title, "billCount": len(d.Bills), "revision": d.Revision, "createdAt": d.Created})
		} else {
			b, err := agentBillData(ctx, tx, a, id, scanEnabled)
			if err != nil {
				return nil, err
			}
			rows, err := tx.Query(ctx, `SELECT t.id::text FROM tabs t JOIN tab_bills tb ON t.id=tb.tab_id WHERE tb.bill_id=$1 AND t.owner_user_id=$2 ORDER BY t.id`, id, a.OwnerID)
			if err != nil {
				return nil, err
			}
			tabs, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return nil, err
			}
			summary := map[string]any{"tabIds": tabs}
			for _, k := range []string{"billId", "billRevision", "title", "restaurantName", "billDate", "createdAt", "totalPaidCents", "totalSource", "subtotalCents", "readyToShare", "provisional", "hasReceipt", "receiptKind", "currency"} {
				summary[k] = b[k]
			}
			results = append(results, summary)
		}
	}
	out[key] = results
	return out, nil
}
