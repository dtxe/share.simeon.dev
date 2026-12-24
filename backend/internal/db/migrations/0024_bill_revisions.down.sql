DROP TABLE agent_delete_previews;
DROP TRIGGER portions_revision ON portions;
DROP TRIGGER dishes_revision ON dishes;
DROP TRIGGER people_revision ON people;
DROP FUNCTION bump_child_bill_revision();
DROP TRIGGER bill_revision ON bill_sessions;
DROP FUNCTION bump_bill_revision();
ALTER TABLE bill_sessions
    DROP COLUMN bill_revision,
    DROP COLUMN total_source,
    DROP COLUMN items_need_review,
    DROP COLUMN total_needs_review,
    DROP COLUMN receipt_kind,
    DROP COLUMN photo_digest;
