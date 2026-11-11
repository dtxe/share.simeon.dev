package cleanup

import (
	"context"
	"os"
	"testing"

	"share/backend/internal/db"
	"share/backend/internal/store"
)

func TestSweepRetainsOldBillAndCleansAuthAndQueue(t *testing.T) {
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
	var user, bill, session, otp, ceremony, path string
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, user)
	if err = pool.QueryRow(ctx, `INSERT INTO bill_sessions (owner_user_id,created_at,updated_at) VALUES ($1,now()-interval '10 years',now()-interval '10 years') RETURNING id`, user).Scan(&bill); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE id=$1`, bill)
	if err = pool.QueryRow(ctx, `INSERT INTO sessions (user_id,token_hash,expires_at) VALUES ($1,gen_random_uuid()::text::bytea,now()-interval '1 day') RETURNING id`, user).Scan(&session); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO otp_codes (email,code_hash,expires_at) VALUES (gen_random_uuid()::text,'x',now()-interval '1 day') RETURNING id`).Scan(&otp); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO webauthn_ceremonies (kind,session_data,expires_at) VALUES ('login','{}',now()-interval '1 day') RETURNING id`).Scan(&ceremony); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&path); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM receipt_deletion_queue WHERE path=$1`, path)
	s := store.New(pool)
	if err = s.EnqueueReceiptDeletion(ctx, path); err != nil {
		t.Fatal(err)
	}
	sweep(ctx, s, &fakeReceiptStorage{})
	var bills, sessions, otps, ceremonies, queued int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM bill_sessions WHERE id=$1), (SELECT count(*) FROM sessions WHERE id=$2), (SELECT count(*) FROM otp_codes WHERE id=$3), (SELECT count(*) FROM webauthn_ceremonies WHERE id=$4), (SELECT count(*) FROM receipt_deletion_queue WHERE path=$5)`, bill, session, otp, ceremony, path).Scan(&bills, &sessions, &otps, &ceremonies, &queued)
	if err != nil || bills != 1 || sessions != 0 || otps != 0 || ceremonies != 0 || queued != 0 {
		t.Fatalf("bill=%d session=%d otp=%d ceremony=%d queue=%d err=%v", bills, sessions, otps, ceremonies, queued, err)
	}
}
