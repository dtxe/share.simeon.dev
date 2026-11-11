-- Saved bills are durable; only unclaimed email-intake drafts have a deadline.
ALTER TABLE bill_sessions ADD COLUMN draft_expires_at TIMESTAMPTZ;
UPDATE bill_sessions b
SET draft_expires_at = LEAST(b.expires_at, i.created_at + interval '7 days')
FROM email_intakes i
WHERE b.id = i.bill_id AND b.owner_user_id = i.temporary_owner_id;
UPDATE bill_sessions b
SET draft_expires_at = LEAST(b.expires_at, e.created_at + interval '7 days')
FROM (
  SELECT bill_id, draft_owner_user_id, MIN(created_at) AS created_at
  FROM email_links WHERE consumed_at IS NULL
  GROUP BY bill_id, draft_owner_user_id
) e
WHERE b.id = e.bill_id AND b.owner_user_id = e.draft_owner_user_id
  AND b.draft_expires_at IS NULL;
DROP INDEX idx_bill_sessions_expires_at;
ALTER TABLE bill_sessions DROP COLUMN expires_at;
