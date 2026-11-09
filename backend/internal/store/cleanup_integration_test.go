package store

import (
	"context"
	"errors"
	"os"
	"testing"

	"share/backend/internal/db"
)

func TestDeleteSessionQueuesReceiptAndCascades(t *testing.T) {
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
	var owner, other, bill, path, run string
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1,$2)`, owner, other)
	if err = pool.QueryRow(ctx, `INSERT INTO bill_sessions (owner_user_id, receipt_image_path, created_at, updated_at) VALUES ($1, gen_random_uuid()::text, now()-interval '10 years', now()-interval '10 years') RETURNING id, receipt_image_path`, owner).Scan(&bill, &path); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM receipt_deletion_queue WHERE path=$1`, path)
	if err = pool.QueryRow(ctx, `INSERT INTO extraction_runs (session_id,strategy,status,max_calls,receipt_cap_cents,reserved_cents,attempt_count) VALUES ($1,'test','success',1,0,0,1) RETURNING id`, bill).Scan(&run); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO extraction_attempts (run_id,attempt,provider,model,status) VALUES ($1,1,'test','test','success')`, run); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	if err = s.DeleteSession(ctx, bill, other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other owner: %v", err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM bill_sessions WHERE id=$1`, bill).Scan(&count); err != nil || count != 1 {
		t.Fatalf("bill lost: %d %v", count, err)
	}
	if err = s.DeleteSession(ctx, bill, owner); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteSession(ctx, bill, owner); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeat: %v", err)
	}
	var bills, attempts, queued int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM bill_sessions WHERE id=$1), (SELECT count(*) FROM extraction_attempts WHERE run_id=$2), (SELECT count(*) FROM receipt_deletion_queue WHERE path=$3)`, bill, run, path).Scan(&bills, &attempts, &queued)
	if err != nil || bills != 0 || attempts != 0 || queued != 1 {
		t.Fatalf("bill=%d attempts=%d queued=%d err=%v", bills, attempts, queued, err)
	}
}
