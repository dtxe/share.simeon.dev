-- A scan belongs to the photo current at its starting bill revision. Keep
-- the boundary across storage-only compression and ordinary bill edits.
ALTER TABLE bill_sessions
    ADD COLUMN receipt_revision BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN currency_review BOOLEAN NOT NULL DEFAULT false;

-- A previous scan can be attributed to a legacy photo with confidence only
-- when the staged digest matches, or the bill has not changed since admission.
UPDATE bill_sessions b SET receipt_revision=b.bill_revision,
    currency_review=EXISTS (
        SELECT FROM agent_receipt_scans s
        LEFT JOIN agent_receipt_uploads u ON u.id=s.upload_id
        WHERE s.bill_id=b.id AND s.error_code='currency_review'
          AND (u.photo_digest=b.photo_digest OR s.bill_revision=b.bill_revision)
    ) WHERE b.receipt_image_path IS NOT NULL;

CREATE FUNCTION track_receipt_review() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.receipt_image_path IS DISTINCT FROM OLD.receipt_image_path
       AND NOT NEW.receipt_image_compressed THEN
        NEW.receipt_revision := OLD.bill_revision + 1;
        -- Re-uploading identical bytes cannot bypass a known currency issue.
        NEW.currency_review := OLD.currency_review AND NEW.photo_digest IS NOT NULL
            AND NEW.photo_digest IS NOT DISTINCT FROM OLD.photo_digest;
    END IF;
    IF NEW.currency_review IS DISTINCT FROM OLD.currency_review THEN
        NEW.bill_revision := OLD.bill_revision + 1;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER receipt_review BEFORE UPDATE OF receipt_image_path, currency_review ON bill_sessions
    FOR EACH ROW EXECUTE FUNCTION track_receipt_review();
