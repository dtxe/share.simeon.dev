-- Keep deleted items out of all live bill, split and public-view queries.
CREATE TABLE deleted_dishes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id UUID NOT NULL REFERENCES bill_sessions(id) ON DELETE CASCADE,
  deletion_order BIGINT GENERATED ALWAYS AS IDENTITY,
  expires_at TIMESTAMPTZ NOT NULL DEFAULT (clock_timestamp() + interval '5 minutes'),
  dish_id UUID NOT NULL,
  name TEXT NOT NULL,
  unit_price_cents BIGINT NOT NULL,
  quantity NUMERIC(10,2) NOT NULL,
  sort_order INT NOT NULL,
  source TEXT NOT NULL,
  -- Person UUID -> numeric shares. Written and read entirely in Postgres.
  portions JSONB NOT NULL
);
CREATE INDEX deleted_dishes_bill ON deleted_dishes(session_id, deletion_order DESC);
CREATE INDEX deleted_dishes_expiry ON deleted_dishes(expires_at);
