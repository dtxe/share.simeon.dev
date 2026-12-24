CREATE TABLE dish_edits (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id UUID NOT NULL REFERENCES bill_sessions(id) ON DELETE CASCADE,
  -- Keep history while the dish is temporarily in deleted_dishes.
  dish_id UUID NOT NULL,
  edit_order BIGINT GENERATED ALWAYS AS IDENTITY,
  expires_at TIMESTAMPTZ NOT NULL DEFAULT (clock_timestamp() + interval '5 minutes'),
  old_name TEXT,
  new_name TEXT,
  old_price BIGINT,
  new_price BIGINT,
  CHECK ((old_name IS NULL) = (new_name IS NULL)),
  CHECK ((old_price IS NULL) = (new_price IS NULL)),
  CHECK (old_name IS NOT NULL OR old_price IS NOT NULL)
);
CREATE INDEX dish_edits_bill ON dish_edits(session_id, edit_order DESC);
CREATE INDEX dish_edits_expiry ON dish_edits(expires_at);
