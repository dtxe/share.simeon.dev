ALTER TABLE tab_bills ADD COLUMN payer_id UUID,
  ADD FOREIGN KEY (payer_id, tab_id) REFERENCES tab_people(id, tab_id);

CREATE TABLE tab_payments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tab_id UUID NOT NULL REFERENCES tabs(id) ON DELETE CASCADE,
  from_id UUID NOT NULL,
  to_id UUID NOT NULL,
  amount_cents BIGINT NOT NULL CHECK (amount_cents BETWEEN 1 AND 25000000000),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (from_id <> to_id),
  FOREIGN KEY (from_id, tab_id) REFERENCES tab_people(id, tab_id),
  FOREIGN KEY (to_id, tab_id) REFERENCES tab_people(id, tab_id)
);
CREATE INDEX idx_tab_payments_tab ON tab_payments(tab_id, created_at DESC, id);
