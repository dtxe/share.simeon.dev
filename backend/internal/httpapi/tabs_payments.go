package httpapi

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type tabPayerInput struct {
	BillID string `json:"billId"`
	// An explicit empty string clears a payer. Reject missing fields.
	PersonID *string `json:"personId"`
}

type tabPaymentInput struct {
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Amount int64  `json:"amountCents"`
}

type tabPayment struct {
	tabPaymentInput
	ID      string    `json:"id"`
	Created time.Time `json:"createdAt"`
}

type sharedTabPayment struct {
	FromName string    `json:"fromName"`
	ToName   string    `json:"toName"`
	Amount   int64     `json:"amountCents"`
	Created  time.Time `json:"createdAt"`
}

// Number duplicate names before filtering the public roster. Payments can
// outlive the bills a person appeared on, so history needs the full roster.
func (d *tabDetail) sharedNames() map[string]string {
	counts := make(map[string]int)
	for _, p := range d.People {
		counts[p.Name]++
	}
	names := make(map[string]string)
	for i, p := range d.People {
		names[p.ID] = p.Name
		if counts[p.Name] > 1 {
			names[p.ID] = fmt.Sprintf("%s · #%d", p.Name, i+1)
		}
	}
	return names
}

// Neither link needs payment or participant IDs in the history.
func (d *tabDetail) sharedPayments(names map[string]string) []sharedTabPayment {
	history := make([]sharedTabPayment, len(d.Payments))
	for i, p := range d.Payments {
		history[i] = sharedTabPayment{
			FromName: names[p.FromID], ToName: names[p.ToID],
			Amount: p.Amount, Created: p.Created,
		}
	}
	return history
}

var errTabPersonInUse = errors.New("person still has payments or bills paid")

func (d *tabDetail) financialPeople() map[string]bool {
	used := make(map[string]bool)
	for _, b := range d.Bills {
		if b.PayerID != nil {
			used[*b.PayerID] = true
		}
	}
	for _, p := range d.Payments {
		used[p.FromID], used[p.ToID] = true, true
	}
	return used
}

func (b *tabPatch) applyPaymentChange(ctx context.Context, tx pgx.Tx, d *tabDetail) error {
	people := make(map[string]bool, len(d.People))
	for _, p := range d.People {
		people[p.ID] = true
	}
	switch {
	case b.Payer != nil:
		x := b.Payer
		if x.PersonID == nil || (*x.PersonID != "" && !people[*x.PersonID]) {
			return errTabInvalid
		}
		for _, bill := range d.Bills {
			if bill.ID == x.BillID {
				_, err := tx.Exec(ctx, `UPDATE tab_bills SET payer_id=NULLIF($3::text,'')::uuid WHERE tab_id=$1 AND bill_id=$2`, d.ID, x.BillID, *x.PersonID)
				return err
			}
		}
		return errTabInvalid
	case b.Payment != nil:
		p := b.Payment
		if len(d.Bills) == 0 || !people[p.FromID] || !people[p.ToID] || p.FromID == p.ToID || p.Amount <= 0 || p.Amount > 50*500_000_000 {
			return errTabInvalid
		}
		_, err := tx.Exec(ctx, `INSERT INTO tab_payments(tab_id,from_id,to_id,amount_cents) VALUES($1,$2,$3,$4)`, d.ID, p.FromID, p.ToID, p.Amount)
		return err
	case b.RemovePaymentID != nil:
		if !validUUID(*b.RemovePaymentID) {
			return errTabInvalid
		}
		result, err := tx.Exec(ctx, `DELETE FROM tab_payments WHERE tab_id=$1 AND id=$2`, d.ID, *b.RemovePaymentID)
		if err == nil && result.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return err
	}
	return nil
}

func (d *tabDetail) loadPayments(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT id::text,from_id::text,to_id::text,amount_cents,created_at FROM tab_payments WHERE tab_id=$1 ORDER BY created_at DESC,id`, d.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	d.Payments = []tabPayment{}
	for rows.Next() {
		var p tabPayment
		if err := rows.Scan(&p.ID, &p.FromID, &p.ToID, &p.Amount, &p.Created); err != nil {
			return err
		}
		d.Payments = append(d.Payments, p)
	}
	return rows.Err()
}

// Positive balances are credits. A repayment reduces the sender's debt and
// the recipient's credit equally. Never treat an unknown payer as a zero.
func (d *tabDetail) calculateBalances(indexes map[string]int) error {
	if !d.Totals.Complete {
		return nil
	}
	for _, b := range d.Bills {
		if b.PayerID == nil || b.Gap != 0 {
			return nil
		}
	}
	balances := make([]int64, len(d.People))
	for i, p := range d.People {
		balances[i] = -p.Owed
	}
	for _, b := range d.Bills {
		if err := safeAdd(&balances[indexes[*b.PayerID]], *b.Total); err != nil {
			return err
		}
	}
	for _, p := range d.Payments {
		if err := safeAdd(&balances[indexes[p.FromID]], p.Amount); err != nil {
			return err
		}
		if err := safeAdd(&balances[indexes[p.ToID]], -p.Amount); err != nil {
			return err
		}
	}
	for i := range d.People {
		d.People[i].Balance = &balances[i]
	}
	return nil
}
