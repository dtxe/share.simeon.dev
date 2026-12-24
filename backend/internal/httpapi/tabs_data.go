package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"share/backend/internal/split"
	"share/backend/internal/store"
)

var errTabConflict = errors.New("stale tab revision")
var errTabInvalid = errors.New("invalid tab input")

const maxSafeCents int64 = 9007199254740991

type tabTotals struct {
	Subtotal      int64 `json:"subtotalCents"`
	Known         int64 `json:"knownTotalPaidCents"`
	Allocated     int64 `json:"allocatedCents"`
	Mapped        int64 `json:"mappedCents"`
	Pending       int64 `json:"pendingCents"`
	Gap           int64 `json:"allocationGapCents"`
	Missing       int   `json:"missingTotalCount"`
	Unassigned    int   `json:"unassignedDishCount"`
	PendingPeople int   `json:"pendingPeopleCount"`
	Complete      bool  `json:"complete"`
}

// Bind each public photo to this view link, bill and current storage object.
// A position in the list could silently serve the wrong photo after reordering.
const tabReceiptKey = `encode(sha256(t.view_token_hash || uuid_send(b.id) || convert_to(b.receipt_image_path, 'UTF8')), 'hex')`

type tabBill struct {
	DishCount        int    `json:"dishCount"`
	PeopleCount      int    `json:"peopleCount"`
	ReadyToShare     bool   `json:"readyToShare"`
	Provisional      bool   `json:"provisional"`
	ReceiptKind      string `json:"receiptKind"`
	BillRevision     string `json:"billRevision"`
	TotalSource      string `json:"totalSource"`
	ItemsNeedReview  bool   `json:"itemsNeedReview"`
	TotalNeedsReview bool   `json:"totalNeedsReview"`

	ReceiptKey *string `json:"-"`
	PayerID    *string `json:"payerId"`
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Date       *string `json:"billDate"`
	Subtotal   int64   `json:"subtotalCents"`
	Total      *int64  `json:"totalPaidCents"`
	Allocated  int64   `json:"allocatedCents"`
	Gap        int64   `json:"allocationGapCents"`
	Unassigned int     `json:"unassignedDishCount"`
	Missing    bool    `json:"missingTotal"`
}
type tabContribution struct {
	BillID string `json:"billId"`
	Owed   int64  `json:"owedCents"`
}
type tabPerson struct {
	Balance       *int64            `json:"balanceCents"`
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Owed          int64             `json:"owedCents"`
	Contributions []tabContribution `json:"contributions"`
}
type tabBillPerson struct {
	ID          string  `json:"id"`
	BillID      string  `json:"billId"`
	Name        string  `json:"name"`
	TabPersonID *string `json:"tabPersonId"`
	Owed        int64   `json:"owedCents"`
}
type tabSuggestion struct {
	Name      string   `json:"name"`
	PersonIDs []string `json:"personIds"`
}
type tabDetail struct {
	AgentEnabled bool            `json:"agentEnabled,omitempty"`
	Payments     []tabPayment    `json:"payments"`
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	Notes        *string         `json:"notes"`
	Revision     string          `json:"revision"`
	Created      time.Time       `json:"createdAt"`
	Updated      time.Time       `json:"updatedAt"`
	ShareExists  bool            `json:"shareLinkExists"`
	EditURL      *string         `json:"editUrl,omitempty"`
	ShareURL     *string         `json:"shareUrl"`
	Bills        []tabBill       `json:"bills"`
	People       []tabPerson     `json:"people"`
	BillPeople   []tabBillPerson `json:"billPeople"`
	Suggestions  []tabSuggestion `json:"suggestedPeople"`
	Totals       tabTotals       `json:"totals"`
}

func safeAdd(a *int64, b int64) error {
	if b > maxSafeCents || b < -maxSafeCents || (b > 0 && *a > maxSafeCents-b) || (b < 0 && *a < -maxSafeCents-b) {
		return errTabInvalid
	}
	*a += b
	return nil
}
func tabNameKey(s string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(strings.Join(strings.Fields(s), " "))))
}

// tabSnapshot is always called inside a repeatable-read (or stronger) transaction.
func tabSnapshot(ctx context.Context, tx pgx.Tx, id, owner, baseURL string) (*tabDetail, error) {
	d := &tabDetail{Bills: []tabBill{}, People: []tabPerson{}, BillPeople: []tabBillPerson{}, Suggestions: []tabSuggestion{}}
	var version int64
	var token, editToken *string
	err := tx.QueryRow(ctx, `SELECT id::text,title,notes,version,created_at,updated_at,share_token,view_token_hash IS NOT NULL,edit_token FROM tabs WHERE id=$1 AND ($2='' OR owner_user_id::text=$2) AND ($3::text IS NULL OR edit_token=$3)`, id, owner, store.GuestToken(ctx)).Scan(&d.ID, &d.Title, &d.Notes, &version, &d.Created, &d.Updated, &token, &d.ShareExists, &editToken)
	if err != nil {
		return nil, err
	}
	if _, guest := store.Guest(ctx); guest || owner == "" {
		token, editToken, d.ShareExists = nil, nil, false
	}
	if editToken != nil {
		u := baseURL + "/edit/" + *editToken
		d.EditURL = &u
	}
	if token != nil {
		u := baseURL + "/t/" + *token
		d.ShareURL = &u
	}
	rows, err := tx.Query(ctx, `SELECT id::text,name FROM tab_people WHERE tab_id=$1 ORDER BY sort_order,id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		p := tabPerson{Contributions: []tabContribution{}}
		if err = rows.Scan(&p.ID, &p.Name); err != nil {
			rows.Close()
			return nil, err
		}
		d.People = append(d.People, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	indexes := map[string]int{}
	for i, p := range d.People {
		indexes[p.ID] = i
	}
	rows, err = tx.Query(ctx, `SELECT b.id::text, COALESCE(NULLIF(b.title,''),NULLIF(b.restaurant_name,''),'Untitled bill'),b.bill_date::text,b.total_paid_cents,b.receipt_kind,b.bill_revision::text,b.total_source,b.items_need_review,b.total_needs_review,tb.payer_id::text,`+tabReceiptKey+` FROM tab_bills tb JOIN bill_sessions b ON b.id=tb.bill_id JOIN tabs t ON t.id=tb.tab_id AND b.owner_user_id=t.owner_user_id WHERE tb.tab_id=$1 ORDER BY tb.sort_order`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b tabBill
		if err = rows.Scan(&b.ID, &b.Title, &b.Date, &b.Total, &b.ReceiptKind, &b.BillRevision, &b.TotalSource, &b.ItemsNeedReview, &b.TotalNeedsReview, &b.PayerID, &b.ReceiptKey); err != nil {
			rows.Close()
			return nil, err
		}
		d.Bills = append(d.Bills, b)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	rev := []string{"version:" + fmt.Sprint(version)}
	for i := range d.Bills {
		b := &d.Bills[i]
		rev = append(rev, "bill:"+b.ID)
		rows, err = tx.Query(ctx, `SELECT p.id::text,p.name,m.tab_person_id::text FROM people p JOIN bill_sessions b ON b.id=p.session_id JOIN tab_bills tb ON tb.bill_id=b.id AND tb.tab_id=$2 JOIN tabs t ON t.id=tb.tab_id AND t.owner_user_id=b.owner_user_id LEFT JOIN tab_person_mappings m ON m.person_id=p.id AND m.tab_id=$2 WHERE p.session_id=$1 ORDER BY p.sort_order,p.id`, b.ID, id)
		if err != nil {
			return nil, err
		}
		ids := []string{}
		start := len(d.BillPeople)
		for rows.Next() {
			var p tabBillPerson
			p.BillID = b.ID
			if err = rows.Scan(&p.ID, &p.Name, &p.TabPersonID); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, p.ID)
			d.BillPeople = append(d.BillPeople, p)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		roster := append([]string(nil), ids...)
		sort.Strings(roster)
		for _, personID := range roster {
			rev = append(rev, "person:"+personID)
		}
		dishes := []split.Dish{}
		rows, err = tx.Query(ctx, `SELECT d.id::text,d.unit_price_cents,d.quantity::float8 FROM dishes d JOIN bill_sessions b ON b.id=d.session_id JOIN tab_bills tb ON tb.bill_id=b.id AND tb.tab_id=$2 JOIN tabs t ON t.id=tb.tab_id AND t.owner_user_id=b.owner_user_id WHERE d.session_id=$1 ORDER BY d.sort_order,d.id`, b.ID, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x split.Dish
			if err = rows.Scan(&x.ID, &x.UnitPriceCents, &x.Quantity); err != nil {
				rows.Close()
				return nil, err
			}
			if math.Abs(float64(x.UnitPriceCents)*x.Quantity) > float64(maxSafeCents) {
				rows.Close()
				return nil, errTabInvalid
			}
			dishes = append(dishes, x)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		portions := []split.Portion{}
		rows, err = tx.Query(ctx, `SELECT p.dish_id::text,p.person_id::text,p.shares::float8 FROM portions p JOIN dishes d ON d.id=p.dish_id JOIN bill_sessions b ON b.id=d.session_id JOIN tab_bills tb ON tb.bill_id=b.id AND tb.tab_id=$2 JOIN tabs t ON t.id=tb.tab_id AND t.owner_user_id=b.owner_user_id WHERE d.session_id=$1`, b.ID, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p split.Portion
			if err = rows.Scan(&p.DishID, &p.PersonID, &p.Shares); err != nil {
				rows.Close()
				return nil, err
			}
			portions = append(portions, p)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		// Bound subtotal before Compute, whose accumulator is int64.
		for _, dish := range dishes {
			if err = safeAdd(&b.Subtotal, dish.LineTotalCents()); err != nil {
				return nil, err
			}
		}
		paid := int64(0)
		b.Missing = b.Total == nil
		if b.Total != nil {
			paid = *b.Total
			if err = safeAdd(&d.Totals.Known, paid); err != nil {
				return nil, err
			}
		} else {
			d.Totals.Missing++
		}
		result := split.Compute(dishes, portions, ids, paid)
		b.DishCount = result.DishCount
		b.PeopleCount = len(result.People)
		b.ReadyToShare = result.ReadyToShare(b.Total)
		b.Provisional = !b.ReadyToShare || b.ItemsNeedReview || b.TotalNeedsReview || b.TotalSource == "derived"
		b.Subtotal = result.SubtotalCents
		b.Unassigned = len(result.UnassignedDishIDs)
		d.Totals.Unassigned += b.Unassigned
		for j, p := range result.People {
			bp := &d.BillPeople[start+j]
			bp.Owed = p.OwedCents
			if err = safeAdd(&b.Allocated, p.OwedCents); err != nil {
				return nil, err
			}
			if bp.TabPersonID == nil {
				d.Totals.PendingPeople++
				if err = safeAdd(&d.Totals.Pending, p.OwedCents); err != nil {
					return nil, err
				}
			} else {
				idx, ok := indexes[*bp.TabPersonID]
				if !ok {
					return nil, errTabInvalid
				}
				person := &d.People[idx]
				if err = safeAdd(&person.Owed, p.OwedCents); err != nil {
					return nil, err
				}
				if n := len(person.Contributions); n > 0 && person.Contributions[n-1].BillID == b.ID {
					if err = safeAdd(&person.Contributions[n-1].Owed, p.OwedCents); err != nil {
						return nil, err
					}
				} else {
					person.Contributions = append(person.Contributions, tabContribution{b.ID, p.OwedCents})
				}
				if err = safeAdd(&d.Totals.Mapped, p.OwedCents); err != nil {
					return nil, err
				}
			}
		}
		b.Gap = paid - b.Allocated
		if b.Gap > maxSafeCents || b.Gap < -maxSafeCents {
			return nil, errTabInvalid
		}
		if err = safeAdd(&d.Totals.Subtotal, b.Subtotal); err != nil {
			return nil, err
		}
		if err = safeAdd(&d.Totals.Allocated, b.Allocated); err != nil {
			return nil, err
		}
	}
	d.Totals.Gap = d.Totals.Known - d.Totals.Allocated
	if d.Totals.Gap > maxSafeCents || d.Totals.Gap < -maxSafeCents {
		return nil, errTabInvalid
	}
	// Evaluate each split independently. A zero balance can hide absent
	// rosters, empty item lists or opposite gaps in two different bills.
	d.Totals.Complete = len(d.Bills) > 0 && d.Totals.PendingPeople == 0
	for _, bill := range d.Bills {
		if bill.Provisional {
			d.Totals.Complete = false
		}
	}
	if err = d.loadPayments(ctx, tx); err != nil {
		return nil, err
	}
	if err = d.calculateBalances(indexes); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(rev)
	hash := sha256.Sum256(raw)
	d.Revision = hex.EncodeToString(hash[:])
	// Ambiguous duplicate names on any one bill are left as separate suggestions.
	groups := map[string][]tabBillPerson{}
	order := []string{}
	for _, p := range d.BillPeople {
		if p.TabPersonID != nil {
			continue
		}
		key := tabNameKey(p.Name)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], p)
	}
	for _, key := range order {
		g := groups[key]
		seen := map[string]bool{}
		ambiguous := false
		for _, p := range g {
			if seen[p.BillID] {
				ambiguous = true
			}
			seen[p.BillID] = true
		}
		if ambiguous {
			for _, p := range g {
				d.Suggestions = append(d.Suggestions, tabSuggestion{p.Name, []string{p.ID}})
			}
		} else {
			suggestion := tabSuggestion{g[0].Name, []string{}}
			for _, p := range g {
				suggestion.PersonIDs = append(suggestion.PersonIDs, p.ID)
			}
			d.Suggestions = append(d.Suggestions, suggestion)
		}
	}
	return d, nil
}
