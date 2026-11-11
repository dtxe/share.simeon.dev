package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"share/backend/internal/config"
	"share/backend/internal/email"
)

func emailLinkTestManager(t *testing.T) *Manager {
	t.Helper()
	url := os.Getenv("EMAIL_LINK_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("EMAIL_LINK_TEST_DATABASE_URL not set (use disposable Postgres)")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	if _, err = admin.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pgcrypto WITH SCHEMA public; CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("email_link_test_%d", time.Now().UnixNano())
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
	migrations, err := filepath.Glob("../db/migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range migrations {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(data)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := NewManager(pool, &config.Config{AnonAccountsEnabled: false, AnonIdentityTransport: "cookie", AnonSessionCookieName: "test_sid", AnonSessionTTLDays: 30, PublicBaseURL: "https://share.example"})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func testEmailUser(t *testing.T, m *Manager, address string) string {
	t.Helper()
	var id string
	if err := m.pool.QueryRow(context.Background(), `INSERT INTO users(email) VALUES(NULLIF($1,'')) RETURNING id::text`, address).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func testEmailBill(t *testing.T, m *Manager, owner string) string {
	t.Helper()
	var id string
	if err := m.pool.QueryRow(context.Background(), `INSERT INTO bill_sessions(owner_user_id,draft_expires_at) VALUES($1,now()+interval '7 days') RETURNING id::text`, owner).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func testEmailLink(t *testing.T, m *Manager, address, bill string) string {
	t.Helper()
	tx, err := m.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	token, expires, err := m.CreateEmailLinkTx(context.Background(), tx, address, bill)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 || time.Until(expires) < 19*time.Minute || time.Until(expires) > EmailLinkTTL {
		t.Fatal("incorrect token/TTL")
	}
	if err = tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	return token
}
func testEmailRequest(t *testing.T, m *Manager, user string) (*http.Request, string) {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/auth/email-link/verify", nil)
	if user == "" {
		return r, ""
	}
	raw, _, err := m.CreateSessionFor(context.Background(), r, user)
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: m.cfg.AnonSessionCookieName, Value: raw})
	return r, raw
}
func assertEmailBillOwner(t *testing.T, m *Manager, bill, want string) {
	t.Helper()
	var got string
	if err := m.pool.QueryRow(context.Background(), `SELECT owner_user_id::text FROM bill_sessions WHERE id=$1`, bill).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("bill owner %s, want %s", got, want)
	}
}

func TestEmailLinkAnonymousMergeDraftAndRotation(t *testing.T) {
	m := emailLinkTestManager(t)
	ctx := context.Background()
	target := testEmailUser(t, m, "owner@example.com")
	temp := testEmailUser(t, m, "")
	draft := testEmailBill(t, m, temp)
	unrelated := testEmailBill(t, m, temp)
	browser := testEmailUser(t, m, "")
	history := testEmailBill(t, m, browser)
	var tab string
	if err := m.pool.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title,share_token) VALUES($1,'Saved history','tv_preserved') RETURNING id::text`, browser).Scan(&tab); err != nil {
		t.Fatal(err)
	}
	if _, err := m.pool.Exec(ctx, `INSERT INTO tab_bills(tab_id,bill_id,sort_order) VALUES($1,$2,0)`, tab, history); err != nil {
		t.Fatal(err)
	}
	token := testEmailLink(t, m, "OWNER@example.com", draft)
	r, old := testEmailRequest(t, m, browser)
	w := httptest.NewRecorder()
	bill, err := m.VerifyEmailLink(ctx, w, r, token, false)
	if err != nil || bill != draft {
		t.Fatalf("redeem = %q, %v", bill, err)
	}
	assertEmailBillOwner(t, m, draft, target)
	var permanent bool
	if err = m.pool.QueryRow(ctx, `SELECT draft_expires_at IS NULL FROM bill_sessions WHERE id=$1`, draft).Scan(&permanent); err != nil || !permanent {
		t.Fatal("claimed draft must become a permanent saved bill")
	}
	var tabOwner, shareToken, member string
	if err = m.pool.QueryRow(ctx, `SELECT t.owner_user_id::text,t.share_token,b.bill_id::text FROM tabs t JOIN tab_bills b ON b.tab_id=t.id WHERE t.id=$1`, tab).Scan(&tabOwner, &shareToken, &member); err != nil || tabOwner != target || shareToken != "tv_preserved" || member != history {
		t.Fatalf("saved Tab lost during email-link merge: owner=%s member=%s err=%v", tabOwner, member, err)
	}
	assertEmailBillOwner(t, m, unrelated, temp)
	assertEmailBillOwner(t, m, history, target)
	if _, err = m.verify(ctx, old); !errors.Is(err, ErrNoSession) {
		t.Fatal("old anonymous session survived")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value == old || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatal("fresh secure session missing")
	}
	sess, err := m.verify(ctx, cookies[0].Value)
	if err != nil || sess.UserID != target {
		t.Fatal("wrong login identity")
	}
	if _, err = m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, false); !errors.Is(err, ErrEmailLinkInvalid) {
		t.Fatal("link replay succeeded")
	}
}

func TestEmailLinkSwitchNeverMergesAuthenticatedAccount(t *testing.T) {
	m := emailLinkTestManager(t)
	ctx := context.Background()
	source := testEmailUser(t, m, "other@example.com")
	bill := testEmailBill(t, m, source)
	token := testEmailLink(t, m, "new@example.com", "")
	r, old := testEmailRequest(t, m, source)
	w := httptest.NewRecorder()
	if _, err := m.VerifyEmailLink(ctx, w, r, token, false); !errors.Is(err, ErrAccountSwitchRequired) {
		t.Fatalf("want confirmation: %v", err)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("cookie issued before confirmation")
	}
	if _, err := m.verify(ctx, old); err != nil {
		t.Fatal("session changed before confirmation")
	}
	if _, err := m.VerifyEmailLink(ctx, w, r, token, true); err != nil {
		t.Fatal(err)
	}
	assertEmailBillOwner(t, m, bill, source)
	var address string
	if err := m.pool.QueryRow(ctx, `SELECT email::text FROM users WHERE id=$1`, source).Scan(&address); err != nil || address != "other@example.com" {
		t.Fatal("source account overwritten")
	}
	if _, err := m.verify(ctx, old); !errors.Is(err, ErrNoSession) {
		t.Fatal("old session not rotated")
	}
}

func TestEmailLinkNoAnonymousRequiredAndConcurrentSingleUse(t *testing.T) {
	m := emailLinkTestManager(t)
	token := testEmailLink(t, m, "new@example.com", "")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := testEmailRequest(t, m, "")
			_, err := m.VerifyEmailLink(context.Background(), httptest.NewRecorder(), r, token, false)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes, invalids := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrEmailLinkInvalid) {
			invalids++
		} else {
			t.Fatal(err)
		}
	}
	if successes != 1 || invalids != 1 {
		t.Fatalf("successes=%d invalids=%d", successes, invalids)
	}
}

func TestEmailLinkFailureRollsBackConsumeMergeAndSession(t *testing.T) {
	m := emailLinkTestManager(t)
	ctx := context.Background()
	browser := testEmailUser(t, m, "")
	bill := testEmailBill(t, m, browser)
	token := testEmailLink(t, m, "target@example.com", "")
	r, old := testEmailRequest(t, m, browser)
	// Force failure after merging but before commit (new session insertion).
	if _, err := m.pool.Exec(ctx, `CREATE FUNCTION reject_session() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test failure'; END $$; CREATE TRIGGER reject_session BEFORE INSERT ON sessions FOR EACH ROW EXECUTE FUNCTION reject_session()`); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if _, err := m.VerifyEmailLink(ctx, w, r, token, false); err == nil {
		t.Fatal("expected failure")
	}
	assertEmailBillOwner(t, m, bill, browser)
	if _, err := m.verify(ctx, old); err != nil {
		t.Fatal("old session deleted on failure")
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("cookie written on rollback")
	}
	if _, err := m.pool.Exec(ctx, `DROP TRIGGER reject_session ON sessions`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, false); err != nil {
		t.Fatalf("token burned on failure: %v", err)
	}
}

type emailLinkSender struct {
	messages []email.Message
	err      error
	onSend   func()
}

func (s *emailLinkSender) Send(_ context.Context, msg email.Message) error {
	s.messages = append(s.messages, msg)
	if s.onSend != nil {
		s.onSend()
	}
	return s.err
}

func TestEmailLinkExpiredRecoveryPreservesDraftAndMailbox(t *testing.T) {
	m := emailLinkTestManager(t)
	ctx := context.Background()
	owner := testEmailUser(t, m, "")
	draft := testEmailBill(t, m, owner)
	old := testEmailLink(t, m, "owner@example.com", draft)
	if _, err := m.pool.Exec(ctx, `UPDATE email_links SET expires_at=now()-interval '1 second', created_at=now()-interval '21 minutes'`); err != nil {
		t.Fatal(err)
	}
	r, _ := testEmailRequest(t, m, "")
	if _, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, old, false); !errors.Is(err, ErrEmailLinkInvalid) {
		t.Fatal("expired link accepted")
	}
	sender := &emailLinkSender{}
	if err := m.RequestEmailLink(ctx, sender, "attacker@example.com", old); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 1 || sender.messages[0].To != "owner@example.com" {
		t.Fatal("recovery redirected to attacker")
	}
	replacement := strings.Split(strings.Split(sender.messages[0].Text, "#token=")[1], "\r\n")[0]
	got, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, replacement, false)
	if err != nil || got != draft {
		t.Fatalf("recovered draft = %q %v", got, err)
	}
	if err = m.RequestEmailLink(ctx, sender, "owner@example.com", ""); !errors.Is(err, ErrEmailLinkCooldown) {
		t.Fatalf("no cooldown: %v", err)
	}
}

func TestEmailLinkDraftCannotClaimAuthenticatedOwner(t *testing.T) {
	m := emailLinkTestManager(t)
	ctx := context.Background()
	owner := testEmailUser(t, m, "")
	draft := testEmailBill(t, m, owner)
	token := testEmailLink(t, m, "recipient@example.com", draft)
	if _, err := m.pool.Exec(ctx, `UPDATE users SET email='upgraded@example.com' WHERE id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	r, _ := testEmailRequest(t, m, "")
	got, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, false)
	if !errors.Is(err, ErrEmailLinkInvalid) || got != "" {
		t.Fatalf("unexpected draft grant: %q %v", got, err)
	}
	assertEmailBillOwner(t, m, draft, owner)
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, _, err = m.CreateEmailLinkTx(ctx, tx, "attacker@example.com", draft); err == nil {
		t.Fatal("bound authenticated bill")
	}
}

func TestEmailLinkRequestDailyCaps(t *testing.T) {
	for _, tc := range []struct {
		name           string
		total, mailbox int
	}{
		{"mailbox", 10, 10}, {"global", 200, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := emailLinkTestManager(t)
			ctx := context.Background()
			_, err := m.pool.Exec(ctx, `INSERT INTO email_links(email,token_hash,expires_at,created_at,is_login_request)
    SELECT CASE WHEN n <= $2 THEN 'owner@example.com' ELSE 'other' || n || '@example.com' END,
    digest(n::text,'sha256'), now()+interval '20 minutes', date_trunc('day',now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC', true FROM generate_series(1,$1::int) n`, tc.total, tc.mailbox)
			if err != nil {
				t.Fatal(err)
			}
			sender := &emailLinkSender{}
			if err = m.RequestEmailLink(ctx, sender, "owner@example.com", ""); !errors.Is(err, ErrEmailLinkCooldown) {
				t.Fatalf("daily cap bypass: %v", err)
			}
			if len(sender.messages) != 0 {
				t.Fatal("sent beyond cap")
			}
			// Intake creation has its own quota and must not depend on login cap.
			_ = testEmailLink(t, m, "intake@example.com", "")
		})
	}
}

func TestEmailLinkRequestSendFailurePreservesAdmission(t *testing.T) {
	m := emailLinkTestManager(t)
	sender := &emailLinkSender{err: errors.New("test send failure")}
	ctx := context.Background()
	sender.onSend = func() {
		var committed int
		if err := m.pool.QueryRow(ctx, `SELECT count(*) FROM email_links WHERE is_login_request`).Scan(&committed); err != nil || committed != 1 {
			t.Fatal("SMTP started before commit")
		}
		tx, err := m.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var unlocked bool
		if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('email_link_requests')) AND pg_try_advisory_xact_lock(hashtext('owner@example.com'))`).Scan(&unlocked); err != nil || !unlocked {
			t.Fatal("SMTP held admission locks")
		}
	}
	if err := m.RequestEmailLink(ctx, sender, "owner@example.com", ""); err == nil {
		t.Fatal("expected send failure")
	}
	var count int
	if err := m.pool.QueryRow(ctx, `SELECT count(*) FROM email_links WHERE is_login_request`).Scan(&count); err != nil || count != 1 {
		t.Fatal("failed delivery lost durable admission")
	}
	sender.err = nil
	if err := m.RequestEmailLink(ctx, sender, "owner@example.com", ""); !errors.Is(err, ErrEmailLinkCooldown) {
		t.Fatalf("failed delivery bypassed cooldown: %v", err)
	}
	// A message accepted before an ambiguous SMTP failure still has a valid
	// committed token, rather than mailing an unusable rolled-back secret.
	token := strings.Split(strings.Split(sender.messages[0].Text, "#token=")[1], "\r\n")[0]
	r, _ := testEmailRequest(t, m, "")
	if _, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, false); err != nil {
		t.Fatal(err)
	}
}

func TestEmailLinkPasskeyOnlyAccountRequiresSwitch(t *testing.T) {
	m := emailLinkTestManager(t)
	ctx := context.Background()
	source := testEmailUser(t, m, "")
	bill := testEmailBill(t, m, source)
	if _, err := m.pool.Exec(ctx, `INSERT INTO webauthn_credentials(user_id,credential_id,credential_json) VALUES($1,$2,'{}')`, source, []byte("credential")); err != nil {
		t.Fatal(err)
	}
	token := testEmailLink(t, m, "target@example.com", "")
	r, _ := testEmailRequest(t, m, source)
	if _, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, false); !errors.Is(err, ErrAccountSwitchRequired) {
		t.Fatalf("missing passkey-only switch gate: %v", err)
	}
	if _, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, true); err != nil {
		t.Fatal(err)
	}
	assertEmailBillOwner(t, m, bill, source)
	var count int
	if err := m.pool.QueryRow(ctx, `SELECT count(*) FROM webauthn_credentials WHERE user_id=$1`, source).Scan(&count); err != nil || count != 1 {
		t.Fatal("passkey account merged")
	}
}

func TestEmailLinkRejectsMissingOrExpiredDraftWithoutBurningToken(t *testing.T) {
	for _, action := range []string{"expire", "delete"} {
		t.Run(action, func(t *testing.T) {
			m := emailLinkTestManager(t)
			ctx := context.Background()
			owner := testEmailUser(t, m, "")
			draft := testEmailBill(t, m, owner)
			token := testEmailLink(t, m, "target@example.com", draft)
			query := `UPDATE bill_sessions SET draft_expires_at=now()-interval '1 second' WHERE id=$1`
			if action == "delete" {
				query = `DELETE FROM bill_sessions WHERE id=$1`
			}
			if _, err := m.pool.Exec(ctx, query, draft); err != nil {
				t.Fatal(err)
			}
			r, _ := testEmailRequest(t, m, "")
			if _, err := m.VerifyEmailLink(ctx, httptest.NewRecorder(), r, token, false); !errors.Is(err, ErrEmailLinkInvalid) {
				t.Fatalf("unavailable draft accepted: %v", err)
			}
			var consumed *time.Time
			if err := m.pool.QueryRow(ctx, `SELECT consumed_at FROM email_links WHERE token_hash=$1`, hashToken(token)).Scan(&consumed); err != nil || consumed != nil {
				t.Fatal("token burned")
			}
		})
	}
}

func TestEmailLinkHeaderTransportAndSameAccountRotation(t *testing.T) {
	m := emailLinkTestManager(t)
	m.cfg.AnonIdentityTransport = "header"
	m.cfg.AnonSessionHeaderName = "X-Test-Session"
	ctx := context.Background()
	target := testEmailUser(t, m, "owner@example.com")
	r := httptest.NewRequest("POST", "/api/auth/email-link/verify", nil)
	old, _, err := m.CreateSessionFor(ctx, r, target)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set(m.cfg.AnonSessionHeaderName, old)
	token := testEmailLink(t, m, "owner@example.com", "")
	w := httptest.NewRecorder()
	if _, err = m.VerifyEmailLink(ctx, w, r, token, false); err != nil {
		t.Fatal(err)
	}
	raw := w.Header().Get(m.cfg.AnonSessionHeaderName)
	if raw == "" || raw == old {
		t.Fatal("header transport not rotated")
	}
	if _, err = m.verify(ctx, old); !errors.Is(err, ErrNoSession) {
		t.Fatal("old session survived")
	}
	sess, err := m.verify(ctx, raw)
	if err != nil || sess.UserID != target {
		t.Fatal("wrong new session")
	}
}
