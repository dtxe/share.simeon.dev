package store

import "context"

// CleanupEmailIntakes is independent of feature configuration: disabling intake
// must not disable deletion of previously accepted sensitive email content.
// Seven days of hash-only login history permits recovery during a draft's life.
func (s *Store) CleanupEmailIntakes(ctx context.Context) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	statements := []string{
		// Saved bills never expire. Bound only private, still-unclaimed intake
		// drafts, including jobs interrupted before their normal finalization.
		`UPDATE bill_sessions b SET draft_expires_at=LEAST(b.draft_expires_at,i.created_at+interval '7 days') FROM email_intakes i WHERE b.id=i.bill_id AND b.owner_user_id=i.temporary_owner_id AND (b.draft_expires_at IS NULL OR b.draft_expires_at>i.created_at+interval '7 days')`,
		`UPDATE bill_sessions b SET draft_expires_at=NULL FROM email_intakes i WHERE b.id=i.bill_id AND b.owner_user_id<>i.temporary_owner_id AND b.draft_expires_at IS NOT NULL`,
		`INSERT INTO receipt_deletion_queue(path) SELECT b.receipt_image_path FROM bill_sessions b JOIN email_intakes i ON b.id=i.bill_id WHERE b.owner_user_id=i.temporary_owner_id AND b.draft_expires_at<=now() AND b.receipt_image_path IS NOT NULL ON CONFLICT(path) DO NOTHING`,
		`DELETE FROM bill_sessions b USING email_intakes i WHERE b.id=i.bill_id AND b.owner_user_id=i.temporary_owner_id AND b.draft_expires_at<=now()`,
		`UPDATE email_outbox SET state='expired',token=NULL,terminal_at=now(),lease_token=NULL,lease_until=NULL WHERE state IN ('queued','sending') AND link_expires_at<=now()`,
		`UPDATE email_intakes SET state='rejected',safe_reason='abandoned',terminal_at=now(),lease_token=NULL,lease_until=NULL WHERE state IN ('queued','processing') AND created_at<now()-interval '7 days'`,
		`UPDATE email_intakes SET source_text='',source_data=NULL,source_mime='',sender='',recipient='',message_id='' WHERE source_expires_at<=now() AND state IN ('finished','rejected') AND (source_data IS NOT NULL OR source_text<>'' OR sender<>'' OR recipient<>'')`,
		`UPDATE email_outbox SET recipient='',in_reply_to='' WHERE terminal_at<now()-interval '24 hours' AND (recipient<>'' OR in_reply_to<>'')`,
		// Preserve cost accounting, not model responses that can echo email text.
		`UPDATE extraction_attempts a SET raw_response=NULL FROM extraction_runs r,email_intakes i WHERE a.run_id=r.id AND r.session_id=i.bill_id AND i.created_at<now()-interval '7 days' AND a.raw_response IS NOT NULL`,
		`DELETE FROM users u USING email_intakes i WHERE u.id=i.temporary_owner_id AND i.created_at<now()-interval '7 days' AND u.email IS NULL AND NOT EXISTS(SELECT 1 FROM bill_sessions WHERE owner_user_id=u.id) AND NOT EXISTS(SELECT 1 FROM sessions WHERE user_id=u.id) AND NOT EXISTS(SELECT 1 FROM webauthn_credentials WHERE user_id=u.id)`,
		`DELETE FROM email_intakes WHERE created_at<now()-interval '30 days' AND state IN ('finished','rejected') AND NOT EXISTS(SELECT 1 FROM email_outbox o WHERE o.intake_id=email_intakes.id AND o.state IN ('queued','sending'))`,
		`DELETE FROM email_links WHERE created_at<now()-interval '7 days' AND expires_at<now()`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
