package store

import (
	"context"
	"os"
	"testing"

	"share/backend/internal/db"
)

// TEST_DATABASE_URL must point to a disposable database: cleanup deletes all
// expired bills, not just the fixtures created by this test.
func TestExpiredBillCleanupCascadesExtractionAttempts(t *testing.T) {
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

	var expired, active, expiredPath string
	for _, fixture := range []struct {
		expiry string
		id     *string
	}{
		{"now() - interval '1 day'", &expired},
		{"now() + interval '1 day'", &active},
	} {
		if err := pool.QueryRow(ctx, `INSERT INTO bill_sessions (expires_at, receipt_image_path) VALUES (`+fixture.expiry+`, gen_random_uuid()::text) RETURNING id`).Scan(fixture.id); err != nil {
			t.Fatal(err)
		}
		var run string
		if err := pool.QueryRow(ctx, `INSERT INTO extraction_runs (session_id, strategy, status, max_calls, receipt_cap_cents, reserved_cents, attempt_count) VALUES ($1, 'test', 'success', 1, 0, 0, 1) RETURNING id`, *fixture.id).Scan(&run); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO extraction_attempts (run_id, attempt, provider, model, status) VALUES ($1, 1, 'test', 'test', 'success')`, run); err != nil {
			t.Fatal(err)
		}
	}

	if err := pool.QueryRow(ctx, `SELECT receipt_image_path FROM bill_sessions WHERE id = $1`, expired).Scan(&expiredPath); err != nil {
		t.Fatal(err)
	}
	if _, err := New(pool).DeleteExpiredBillSessions(ctx); err != nil {
		t.Fatal(err)
	}
	var expiredCount, activeCount, queuedCount, billsCount int
	err = pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM extraction_attempts a JOIN extraction_runs r ON r.id = a.run_id WHERE r.session_id = $1),
		(SELECT count(*) FROM extraction_attempts a JOIN extraction_runs r ON r.id = a.run_id WHERE r.session_id = $2),
		(SELECT count(*) FROM receipt_deletion_queue WHERE path = $3),
		(SELECT count(*) FROM bill_sessions WHERE id = $1)`, expired, active, expiredPath).Scan(&expiredCount, &activeCount, &queuedCount, &billsCount)
	if err != nil {
		t.Fatal(err)
	}
	if expiredCount != 0 || activeCount != 1 || queuedCount != 1 || billsCount != 0 {
		t.Fatalf("expired attempts=%d, active attempts=%d, queued receipts=%d, expired bills=%d", expiredCount, activeCount, queuedCount, billsCount)
	}
}
