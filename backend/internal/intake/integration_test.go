package intake

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/email"
	"share/backend/internal/llm"
)

type channelSender chan email.Message

func (s channelSender) Send(ctx context.Context, m email.Message) error {
	select {
	case s <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type recordingSender struct {
	messages []email.Message
	err      error
}

func (s *recordingSender) Send(_ context.Context, m email.Message) error {
	s.messages = append(s.messages, m)
	return s.err
}

func TestIntakeIntegration(t *testing.T) {
	dsn := os.Getenv("INTAKE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("INTAKE_TEST_DATABASE_URL not set; requires disposable email_worker database")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.Database != "email_worker" {
		t.Fatal("refusing destructive test outside disposable email_worker database")
	}
	if err = db.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	manager, err := auth.NewManager(pool, &config.Config{PublicBaseURL: "https://share.example"})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reset := func() {
		t.Helper()
		exec(`TRUNCATE users,bill_sessions,email_intakes,email_links,receipt_deletion_queue CASCADE`)
	}
	makeService := func(sender *recordingSender, calls *atomic.Int32) *Service {
		return New(pool, webhookService().opts, manager, sender,
			func(ctx context.Context, billID, text string, data []byte, mime string) (llm.ReceiptInput, string, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("missing callback timeout")
				}
				return llm.ReceiptInput{Text: text}, "", nil
			},
			func(ctx context.Context, billID, ownerID string, input llm.ReceiptInput) error {
				calls.Add(1)
				_, err := pool.Exec(ctx, `UPDATE bill_sessions SET title='Processed' WHERE id=$1 AND owner_user_id=$2`, billID, ownerID)
				return err
			})
	}
	post := func(s *Service, p map[string]any) int {
		t.Helper()
		raw := encoded(t, p)
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(raw)))
		r.Header.Set("X-Webhook-Signature", signature(raw, s.opts.WebhookKey))
		w := httptest.NewRecorder()
		s.HandleWebhook(w, r)
		return w.Code
	}
	admit := func(s *Service) {
		t.Helper()
		if code := post(s, fixture()); code != 200 {
			t.Fatalf("admission status %d", code)
		}
	}
	run := func(s *Service) {
		t.Helper()
		if err := s.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("concurrent redelivery one bill and private link", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		var wg sync.WaitGroup
		for i := 0; i < 12; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				code := post(s, fixture())
				if code != 200 && code != 503 {
					t.Errorf("unexpected concurrency status %d", code)
				}
			}()
		}
		wg.Wait()
		admit(s) // Saturated callers can safely redeliver after Retry-After.
		if count(`SELECT count(*) FROM email_intakes`) != 1 {
			t.Fatal("dedupe race")
		}
		run(s)
		run(s)
		admit(s)
		run(s)
		if calls.Load() != 1 || len(sender.messages) != 1 || count(`SELECT count(*) FROM bill_sessions`) != 1 || count(`SELECT count(*) FROM users WHERE email IS NOT NULL`) != 0 || count(`SELECT count(*) FROM sessions`) != 0 || count(`SELECT count(*) FROM bill_sessions WHERE view_token_hash IS NOT NULL`) != 0 {
			t.Fatal("duplicate extraction or implicit identity/public sharing")
		}
		if count(`SELECT count(*) FROM email_links`) != 1 || count(`SELECT count(*) FROM email_outbox WHERE state='delivered' AND token IS NULL`) != 1 {
			t.Fatal("missing atomic link/outbox completion")
		}
		if count(`SELECT count(*) FROM bill_sessions WHERE draft_expires_at<now()+interval '8 days'`) != 1 {
			t.Fatal("temporary draft not short-lived")
		}
	})
	t.Run("ambiguous sources produce manual draft without paid work", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		p := fixture()
		p["attachments"] = []any{part([]byte("%PDF-1.7 one"), "attachment"), part([]byte("%PDF-1.7 two"), "attachment")}
		if post(s, p) != 200 {
			t.Fatal("admit")
		}
		run(s)
		if calls.Load() != 0 || len(sender.messages) != 1 || !strings.Contains(sender.messages[0].Text, "manual entry") {
			t.Fatal("ambiguous work was charged or no failure draft")
		}
	})
	t.Run("expired processing recovered manual and fenced", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		j, err := s.claimIntake(ctx)
		if err != nil || j == nil {
			t.Fatal(err)
		}
		// A second replica cannot claim an active lease.
		active, err := s.claimIntake(ctx)
		if err != nil || active != nil {
			t.Fatal("active worker overlapped")
		}
		exec(`UPDATE email_intakes SET lease_until=now()-interval '1 second'`)
		run(s)
		if err = s.finalize(ctx, j); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 || len(sender.messages) != 1 || count(`SELECT count(*) FROM bill_sessions`) != 1 || count(`SELECT count(*) FROM email_outbox`) != 1 {
			t.Fatal("ambiguous callback repeated or stale worker finalized")
		}
	})
	t.Run("completed callback crash does not repeat paid extraction", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		j, err := s.claimIntake(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.process(ctx, j.billID, j.ownerID, llm.ReceiptInput{Text: "receipt"}); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE email_intakes SET lease_until=now()-interval '1 second'`)
		run(s)
		if calls.Load() != 1 || count(`SELECT count(*) FROM bill_sessions WHERE title='Processed'`) != 1 {
			t.Fatal("completed work repeated or overwritten")
		}
	})
	t.Run("finalization rollback preserves atomic login and outbox", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		j, err := s.claimIntake(ctx)
		if err != nil {
			t.Fatal(err)
		}
		exec(`ALTER TABLE email_outbox RENAME TO email_outbox_unavailable`)
		finalizeErr := s.finalize(ctx, j)
		exec(`ALTER TABLE email_outbox_unavailable RENAME TO email_outbox`)
		if finalizeErr == nil || count(`SELECT count(*) FROM email_links`) != 0 || count(`SELECT count(*) FROM email_intakes WHERE state='processing'`) != 1 {
			t.Fatal("partial finalization committed")
		}
		if err = s.finalize(ctx, j); err != nil {
			t.Fatal(err)
		}
		if count(`SELECT count(*) FROM email_links`) != 1 || count(`SELECT count(*) FROM email_outbox`) != 1 {
			t.Fatal("retry did not atomically finalize")
		}
	})
	t.Run("SMTP transient retry stable ID no extraction replay", func(t *testing.T) {
		reset()
		sender := &recordingSender{err: &textproto.Error{Code: 421, Msg: "later"}}
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		run(s)
		if count(`SELECT count(*) FROM email_outbox WHERE state='queued' AND token IS NOT NULL AND attempts=1 AND next_attempt_at>now()`) != 1 {
			t.Fatal("transient not backed off")
		}
		exec(`UPDATE email_outbox SET next_attempt_at=now()`)
		sender.err = nil
		run(s)
		if calls.Load() != 1 || len(sender.messages) != 2 || sender.messages[0].MessageID != sender.messages[1].MessageID || sender.messages[0].Text != sender.messages[1].Text || count(`SELECT count(*) FROM email_outbox WHERE token IS NULL AND state='delivered'`) != 1 {
			t.Fatal("unstable/replayed SMTP retry")
		}
	})
	t.Run("SMTP permanent failure erases token", func(t *testing.T) {
		reset()
		sender := &recordingSender{err: &textproto.Error{Code: 550, Msg: "no"}}
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		run(s)
		run(s)
		if len(sender.messages) != 1 || count(`SELECT count(*) FROM email_outbox WHERE state='dead' AND token IS NULL`) != 1 {
			t.Fatal("permanent delivery retried")
		}
	})
	t.Run("expired link never sent", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		if err := s.processIntake(ctx); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE email_outbox SET link_expires_at=now()-interval '1 second'`)
		run(s)
		if len(sender.messages) != 0 || count(`SELECT count(*) FROM email_outbox WHERE state='expired' AND token IS NULL`) != 1 {
			t.Fatal("expired login sent")
		}
	})
	t.Run("signed unsupported and unauthenticated mail durable terminal", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		p := fixture()
		p["dmarc"] = false
		if post(s, p) != 200 {
			t.Fatal("signed mail not acknowledged")
		}
		run(s)
		if calls.Load() != 0 || len(sender.messages) != 0 || count(`SELECT count(*) FROM email_intakes WHERE state='rejected'`) != 1 {
			t.Fatal("backscatter or paid work on untrusted sender")
		}
	})
	t.Run("sender quota durable duplicate bypass only", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		for i := 0; i < 10; i++ {
			p := fixture()
			p["messageId"] = fmt.Sprintf("<receipt-%d@example.com>", i)
			if post(s, p) != 200 {
				t.Fatal("premature quota")
			}
		}
		p := fixture()
		p["messageId"] = "<receipt-0@example.com>"
		if post(s, p) != 200 {
			t.Fatal("duplicate blocked at quota")
		}
		p["messageId"] = "<new@example.com>"
		if post(s, p) != 503 {
			t.Fatal("sender quota not enforced")
		}
	})
	t.Run("global quota and queue cap fail closed", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		exec(`INSERT INTO email_intakes(dedupe_key,payload_digest,sender_key,state) SELECT digest('dedupe-'||i,'sha256'),digest('payload-'||i,'sha256'),digest('sender-'||i,'sha256'),'rejected' FROM generate_series(1,200) i`)
		if post(s, fixture()) != 503 {
			t.Fatal("global quota not enforced")
		}
		reset()
		exec(`INSERT INTO email_intakes(dedupe_key,payload_digest,sender_key,state,created_at) SELECT digest('dedupe-'||i,'sha256'),digest('payload-'||i,'sha256'),digest('sender-'||i,'sha256'),'queued',now()-interval '2 days' FROM generate_series(1,1000) i`)
		if post(s, fixture()) != 503 {
			t.Fatal("queue cap not enforced")
		}
	})
	t.Run("staging capacity fails closed", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		exec(`INSERT INTO email_intakes(dedupe_key,payload_digest,sender_key,state,source_data) SELECT digest('dedupe-'||i,'sha256'),digest('payload-'||i,'sha256'),digest('sender-'||i,'sha256'),'queued',decode(repeat('ff',10485760),'hex') FROM generate_series(1,26) i`)
		if post(s, fixture()) != 503 {
			t.Fatal("storage cap not enforced")
		}
	})
	t.Run("prepare error with preview durably queues deletion", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		s.prepare = func(context.Context, string, string, []byte, string) (llm.ReceiptInput, string, error) {
			return llm.ReceiptInput{}, "private/failed.jpg", errors.New("conversion failed")
		}
		admit(s)
		run(s)
		if calls.Load() != 0 || count(`SELECT count(*) FROM receipt_deletion_queue WHERE path='private/failed.jpg'`) != 1 || count(`SELECT count(*) FROM email_outbox WHERE manual_review`) != 1 {
			t.Fatal("failed preview orphaned or extraction attempted")
		}
	})
	t.Run("preview persisted before processing", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		s.prepare = func(context.Context, string, string, []byte, string) (llm.ReceiptInput, string, error) {
			return llm.ReceiptInput{Text: "receipt"}, "private/preview.jpg", nil
		}
		s.process = func(ctx context.Context, billID, ownerID string, input llm.ReceiptInput) error {
			if count(`SELECT count(*) FROM bill_sessions WHERE id=$1 AND receipt_image_path='private/preview.jpg'`, billID) != 1 {
				t.Fatal("preview not persisted")
			}
			calls.Add(1)
			return nil
		}
		admit(s)
		run(s)
		if calls.Load() != 1 || count(`SELECT count(*) FROM bill_sessions WHERE draft_expires_at<now()+interval '8 days'`) != 1 {
			t.Fatal("not processed or temporary preview draft expiry extended")
		}
	})
	t.Run("changed owner cannot get retargeted login or expiry", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		j, err := s.claimIntake(ctx)
		if err != nil {
			t.Fatal(err)
		}
		exec(`WITH u AS(INSERT INTO users DEFAULT VALUES RETURNING id) UPDATE bill_sessions SET owner_user_id=u.id,draft_expires_at=NULL FROM u`)
		if err = s.finalize(ctx, j); err != nil {
			t.Fatal(err)
		}
		if count(`SELECT count(*) FROM email_links`) != 0 || count(`SELECT count(*) FROM email_intakes WHERE safe_reason='owner_changed' AND state='rejected'`) != 1 || count(`SELECT count(*) FROM bill_sessions WHERE draft_expires_at IS NULL`) != 1 {
			t.Fatal("changed owner received private login or shortened expiry")
		}
	})
	t.Run("Run delivers while extraction is blocked", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		if err := s.processIntake(ctx); err != nil {
			t.Fatal(err)
		}
		p := fixture()
		p["messageId"] = "<second@example.com>"
		if post(s, p) != 200 {
			t.Fatal("admit")
		}
		messages := make(channelSender, 1)
		s.sender = messages
		started := make(chan struct{})
		s.process = func(ctx context.Context, _, _ string, _ llm.ReceiptInput) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		done := make(chan struct{})
		go func() { s.Run(runCtx); close(done) }()
		select {
		case <-started:
		case <-runCtx.Done():
			t.Fatal("extraction not started")
		}
		select {
		case <-messages:
		case <-runCtx.Done():
			t.Fatal("outbox starved behind extraction")
		}
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("workers failed to stop")
		}
	})
	t.Run("retention and merge do not cascade intake", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		run(s)
		var temp, bill, canonical string
		if err = pool.QueryRow(ctx, `SELECT temporary_owner_id::text,bill_id::text FROM email_intakes`).Scan(&temp, &bill); err != nil {
			t.Fatal(err)
		}
		if err = pool.QueryRow(ctx, `INSERT INTO users(email) VALUES('canonical@example.com') RETURNING id::text`).Scan(&canonical); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE bill_sessions SET owner_user_id=$1 WHERE id=$2`, canonical, bill)
		exec(`DELETE FROM users WHERE id=$1`, temp)
		if count(`SELECT count(*) FROM email_intakes`) != 1 || count(`SELECT count(*) FROM email_outbox`) != 1 {
			t.Fatal("merge cascaded intake")
		}
		exec(`UPDATE email_intakes SET source_expires_at=now()-interval '1 second'`)
		run(s)
		if count(`SELECT count(*) FROM email_intakes WHERE source_text='' AND source_data IS NULL AND sender='' AND recipient=''`) != 1 {
			t.Fatal("source/PII retention exceeded")
		}
	})
	t.Run("raw extraction telemetry purged but claimed bill accounting retained", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		run(s)
		exec(`WITH r AS (INSERT INTO extraction_runs(session_id,strategy,status,max_calls,receipt_cap_cents,reserved_cents,attempt_count) SELECT bill_id,'baseline','success',1,2,2,1 FROM email_intakes RETURNING id) INSERT INTO extraction_attempts(run_id,provider,model,status,raw_response) SELECT id,'fake','fake','success',decode('abcd','hex') FROM r`)
		// A redeemed bill is permanent. Expired unclaimed drafts, by contrast,
		// are deleted with their bill-scoped telemetry by the retention sweep.
		exec(`WITH u AS (INSERT INTO users(email) VALUES('claimed-telemetry@example.com') RETURNING id) UPDATE bill_sessions SET owner_user_id=u.id,draft_expires_at=NULL FROM u`)
		exec(`UPDATE email_intakes SET created_at=now()-interval '8 days'`)
		run(s)
		if count(`SELECT count(*) FROM extraction_attempts WHERE raw_response IS NULL`) != 1 || count(`SELECT count(*) FROM extraction_runs`) != 1 {
			t.Fatal("telemetry retention/accounting incorrect")
		}
	})
	t.Run("abandoned source hard expiry and temp owner cleanup", func(t *testing.T) {
		reset()
		sender := new(recordingSender)
		var calls atomic.Int32
		s := makeService(sender, &calls)
		admit(s)
		if _, err := s.claimIntake(ctx); err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE email_intakes SET created_at=now()-interval '8 days',source_expires_at=now()-interval '1 day'`)
		exec(`DELETE FROM bill_sessions`)
		run(s)
		if calls.Load() != 0 || count(`SELECT count(*) FROM users`) != 0 || count(`SELECT count(*) FROM email_intakes WHERE state='rejected' AND source_text=''`) != 1 {
			t.Fatal("abandoned data/temp owner retained")
		}
	})
	t.Run("database unavailable fails closed", func(t *testing.T) {
		closed, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		closed.Close()
		s := New(closed, webhookService().opts, nil, nil, nil, nil)
		if post(s, fixture()) != 503 {
			t.Fatal("unavailable admission acknowledged")
		}
	})
	reset()
}
