ALTER TABLE bill_sessions
    ADD COLUMN bill_revision BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN total_source TEXT NOT NULL DEFAULT 'unknown' CHECK (total_source IN ('unknown','entered','scanned','derived')),
    ADD COLUMN items_need_review BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN total_needs_review BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN receipt_kind TEXT NOT NULL DEFAULT 'none' CHECK (receipt_kind IN ('none','unknown','photo','pdf_preview')),
    ADD COLUMN photo_digest BYTEA CHECK (octet_length(photo_digest) = 32);

-- A legacy JPEG may be the first page of a PDF. Prior intake records are
-- temporary and do not track subsequent replacements, so fail closed.
UPDATE bill_sessions SET receipt_kind = 'unknown' WHERE receipt_image_path IS NOT NULL;
CREATE INDEX bill_photo_digest ON bill_sessions(owner_user_id, photo_digest) WHERE photo_digest IS NOT NULL;

-- All editors observe the same monotonic revision. Share tokens, telemetry,
-- and storage-only recompression do not change the logical bill.
CREATE FUNCTION bump_bill_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF ROW(NEW.title, NEW.restaurant_name, NEW.bill_date, NEW.notes, NEW.total_paid_cents,
           NEW.subtotal_cents, NEW.total_source, NEW.items_need_review, NEW.total_needs_review,
           NEW.receipt_kind, NEW.photo_digest)
       IS DISTINCT FROM
       ROW(OLD.title, OLD.restaurant_name, OLD.bill_date, OLD.notes, OLD.total_paid_cents,
           OLD.subtotal_cents, OLD.total_source, OLD.items_need_review, OLD.total_needs_review,
           OLD.receipt_kind, OLD.photo_digest)
       OR (NEW.receipt_image_path IS DISTINCT FROM OLD.receipt_image_path AND NOT NEW.receipt_image_compressed)
    THEN
        NEW.bill_revision := OLD.bill_revision + 1;
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER bill_revision BEFORE UPDATE ON bill_sessions
    FOR EACH ROW EXECUTE FUNCTION bump_bill_revision();

CREATE FUNCTION bump_child_bill_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    bill UUID;
BEGIN
    IF TG_TABLE_NAME = 'portions' THEN
        -- A cascading dish delete is already covered by its own trigger.
        SELECT session_id INTO bill FROM dishes WHERE id = COALESCE(NEW.dish_id, OLD.dish_id);
    ELSE
        bill := COALESCE(NEW.session_id, OLD.session_id);
    END IF;
    UPDATE bill_sessions SET bill_revision = bill_revision + 1, updated_at = now() WHERE id = bill;
    RETURN NULL;
END;
$$;
CREATE TRIGGER people_revision AFTER INSERT OR UPDATE OR DELETE ON people
    FOR EACH ROW EXECUTE FUNCTION bump_child_bill_revision();
CREATE TRIGGER dishes_revision AFTER INSERT OR UPDATE OR DELETE ON dishes
    FOR EACH ROW EXECUTE FUNCTION bump_child_bill_revision();
CREATE TRIGGER portions_revision AFTER INSERT OR UPDATE OR DELETE ON portions
    FOR EACH ROW EXECUTE FUNCTION bump_child_bill_revision();

CREATE TABLE agent_delete_previews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    binding TEXT NOT NULL,
    operation TEXT NOT NULL,
    target UUID NOT NULL,
    revision TEXT NOT NULL,
    memberships UUID[] NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + interval '5 minutes')
);
CREATE INDEX agent_delete_previews_expiry ON agent_delete_previews(expires_at);
