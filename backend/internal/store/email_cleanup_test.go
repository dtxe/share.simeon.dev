package store

import (
	"context"
	"os"
	"testing"

	"share/backend/internal/db"
)

func TestEmailRetentionClampsInterruptedDraftWithoutRunningWorkers(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable Postgres database")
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
	var temporary, claimedOwner, draft, claimed, ordinary, receipt, intakeID, oldLink, recentLink string
	for _, id := range []*string{&temporary, &claimedOwner} {
		if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	for _, bill := range []struct {
		id    *string
		owner string
	}{{&draft, temporary}, {&claimed, claimedOwner}} {
		if err := pool.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id,draft_expires_at) VALUES($1,now()+interval '60 days') RETURNING id::text`, bill.owner).Scan(bill.id); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.QueryRow(ctx, `UPDATE bill_sessions SET receipt_image_path=gen_random_uuid()::text WHERE id=$1 RETURNING receipt_image_path`, draft).Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id,created_at) VALUES($1,now()-interval '10 years') RETURNING id::text`, temporary).Scan(&ordinary); err != nil {
		t.Fatal(err)
	}
	for _, bill := range []string{draft, claimed} {
		if err := pool.QueryRow(ctx, `INSERT INTO email_intakes(dedupe_key,payload_digest,sender_key,source_text,state,bill_id,temporary_owner_id,created_at,source_expires_at)
		VALUES(digest(gen_random_uuid()::text,'sha256'),digest('payload','sha256'),digest('sender','sha256'),'private receipt body','processing',$1,$2,now()-interval '8 days',now()-interval '1 day') RETURNING id::text`, bill, temporary).Scan(&intakeID); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []struct {
		id  *string
		age string
	}{{&oldLink, "8 days"}, {&recentLink, "1 day"}} {
		if err := pool.QueryRow(ctx, `INSERT INTO email_links(email,token_hash,created_at,expires_at) VALUES('retention@example.org',digest(gen_random_uuid()::text,'sha256'),now()-$1::interval,now()-interval '1 hour') RETURNING id::text`, link.age).Scan(link.id); err != nil {
			t.Fatal(err)
		}
	}
	// This is exactly the shared global cleanup entry point: no intake service,
	// configuration, enabled flag, SMTP or paid provider is involved.
	if err := New(pool).CleanupEmailIntakes(ctx); err != nil {
		t.Fatal(err)
	}
	var drafts, claimedPermanent, ordinaryPermanent, queued int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM bill_sessions WHERE id=$1),
		(SELECT count(*) FROM bill_sessions WHERE id=$2 AND draft_expires_at IS NULL),
		(SELECT count(*) FROM bill_sessions WHERE id=$3 AND draft_expires_at IS NULL),
		(SELECT count(*) FROM receipt_deletion_queue WHERE path=$4)`, draft, claimed, ordinary, receipt).Scan(&drafts, &claimedPermanent, &ordinaryPermanent, &queued); err != nil {
		t.Fatal(err)
	}
	if drafts != 0 || claimedPermanent != 1 || ordinaryPermanent != 1 || queued != 1 {
		t.Fatalf("expired drafts=%d claimed=%d ordinary=%d receipt queued=%d", drafts, claimedPermanent, ordinaryPermanent, queued)
	}
	var state, source string
	if err := pool.QueryRow(ctx, `SELECT state,source_text FROM email_intakes WHERE id=$1`, intakeID).Scan(&state, &source); err != nil || state != "rejected" || source != "" {
		t.Fatalf("abandoned intake state=%q source-cleared=%v err=%v", state, source == "", err)
	}
	var oldCount, recentCount int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM email_links WHERE id=$1),(SELECT count(*) FROM email_links WHERE id=$2)`, oldLink, recentLink).Scan(&oldCount, &recentCount); err != nil || oldCount != 0 || recentCount != 1 {
		t.Fatalf("old=%d recent=%d err=%v", oldCount, recentCount, err)
	}
}
