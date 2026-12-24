package db

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEmailSchemaUpgradeToDurableBillsAndTabs(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable database")
	}
	ctx := context.Background()
	admin, err := New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	if _, err = admin.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pgcrypto WITH SCHEMA public; CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("tabs_upgrade_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`) })
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	apply := func(name string) {
		t.Helper()
		data, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(data)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".up.sql") && entry.Name() < "0017_" {
			apply(entry.Name())
		}
	}
	var temporary, owner, ordinary, draft, claimed string
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&temporary); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO users(email) VALUES('claimed@example.org') RETURNING id::text`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	for _, bill := range []struct {
		id    *string
		owner string
	}{{&ordinary, temporary}, {&draft, temporary}, {&claimed, owner}} {
		if err = pool.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id,receipt_image_path,total_paid_cents,created_at,expires_at) VALUES($1,'historic.jpg',12345,now()-interval '10 years',now()+interval '60 days') RETURNING id::text`, bill.owner).Scan(bill.id); err != nil {
			t.Fatal(err)
		}
	}
	for _, bill := range []string{draft, claimed} {
		if _, err = pool.Exec(ctx, `INSERT INTO email_intakes(dedupe_key,payload_digest,sender_key,state,bill_id,temporary_owner_id,created_at) VALUES(digest(gen_random_uuid()::text,'sha256'),digest('body','sha256'),digest('sender','sha256'),'finished',$1,$2,now()-interval '2 days')`, bill, temporary); err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		t.Helper()
		var count, permanent int
		if err = pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE draft_expires_at IS NULL) FROM bill_sessions WHERE receipt_image_path='historic.jpg' AND total_paid_cents=12345`).Scan(&count, &permanent); err != nil || count != 3 || permanent != 2 {
			t.Fatalf("bills=%d permanent=%d err=%v", count, permanent, err)
		}
		var deadline time.Time
		if err = pool.QueryRow(ctx, `SELECT draft_expires_at FROM bill_sessions WHERE id=$1`, draft).Scan(&deadline); err != nil || time.Until(deadline) < 4*24*time.Hour || time.Until(deadline) > 6*24*time.Hour {
			t.Fatalf("draft deadline=%s err=%v", deadline, err)
		}
		var oldColumn bool
		if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=$1 AND table_name='bill_sessions' AND column_name='expires_at')`, schema).Scan(&oldColumn); err != nil || oldColumn {
			t.Fatalf("general bill expiry still exists: %v", err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES($1,'Upgrade test')`, owner); err != nil {
			t.Fatal(err)
		}
	}
	upgrade := func() {
		for _, entry := range entries {
			if name := entry.Name(); name >= "0017_" && strings.HasSuffix(name, ".up.sql") {
				apply(name)
			}
		}
		check()
	}
	upgrade()
	for i := len(entries) - 1; i >= 0; i-- {
		if name := entries[i].Name(); name >= "0017_" && strings.HasSuffix(name, ".down.sql") {
			apply(name)
		}
	}
	upgrade()
}
