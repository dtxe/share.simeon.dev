DROP TRIGGER receipt_review ON bill_sessions;
DROP FUNCTION track_receipt_review();
ALTER TABLE bill_sessions DROP COLUMN currency_review, DROP COLUMN receipt_revision;
