package auth

import (
	"context"
	"os"
	"testing"

	"share/backend/internal/db"
)

func TestMergesPreserveTabsAndRevokeSessions(t *testing.T) {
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
	t.Cleanup(pool.Close)
	manager := &Manager{pool: pool}
	for _, kind := range []string{"email", "anonymous"} {
		t.Run(kind, func(t *testing.T) {
			var source, target, tab, bill string
			if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&source); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES (gen_random_uuid()::text || '@example.test') RETURNING id::text`).Scan(&target); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = pool.Exec(ctx, `DELETE FROM tabs WHERE id=$1`, tab)
				_, _ = pool.Exec(ctx, `DELETE FROM bill_sessions WHERE id=$1`, bill)
				_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1,$2)`, source, target)
			})
			if err := pool.QueryRow(ctx, `INSERT INTO tabs (owner_user_id,title,share_token,view_token_hash) VALUES ($1,'Tab','tv_test',decode('01','hex')) RETURNING id::text`, source).Scan(&tab); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO bill_sessions (owner_user_id) VALUES ($1) RETURNING id::text`, source).Scan(&bill); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO tab_bills (tab_id,bill_id,sort_order) VALUES ($1,$2,0)`, tab, bill); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO sessions (user_id,token_hash,expires_at) VALUES ($1,gen_random_bytes(32),now()+interval '1 day')`, source); err != nil {
				t.Fatal(err)
			}
			if kind == "email" {
				var email string
				if err := pool.QueryRow(ctx, `SELECT email FROM users WHERE id=$1`, target).Scan(&email); err != nil {
					t.Fatal(err)
				}
				got, err := manager.AttachEmailOrMerge(ctx, source, email)
				if err != nil || got != target {
					t.Fatalf("merge: %s %v", got, err)
				}
			} else {
				ok, err := manager.MergeAnonymousInto(ctx, source, target)
				if err != nil || !ok {
					t.Fatalf("merge: %v %v", ok, err)
				}
			}
			var owner, billOwner, token string
			var sessions int
			if err := pool.QueryRow(ctx, `SELECT t.owner_user_id::text,b.owner_user_id::text,t.share_token,(SELECT count(*) FROM sessions WHERE user_id=$3) FROM tabs t JOIN tab_bills tb ON tb.tab_id=t.id JOIN bill_sessions b ON b.id=tb.bill_id WHERE t.id=$1 AND b.id=$2`, tab, bill, source).Scan(&owner, &billOwner, &token, &sessions); err != nil {
				t.Fatal(err)
			}
			if owner != target || billOwner != target || token != "tv_test" || sessions != 0 {
				t.Fatalf("owner=%s billOwner=%s token=%s sessions=%d", owner, billOwner, token, sessions)
			}
		})
	}
}
