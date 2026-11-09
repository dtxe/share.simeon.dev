-- Composite keys ensure a mapping cannot cross a bill or Tab boundary.
ALTER TABLE people ADD CONSTRAINT people_id_session_unique UNIQUE (id, session_id);

CREATE TABLE tabs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_user_id UUID NOT NULL REFERENCES users(id),
  title TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
  notes TEXT CHECK (notes IS NULL OR char_length(notes) <= 500),
  version BIGINT NOT NULL DEFAULT 1,
  view_token_hash BYTEA UNIQUE,
  share_token TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tabs_owner ON tabs(owner_user_id);

CREATE TABLE tab_bills (
  tab_id UUID NOT NULL REFERENCES tabs(id) ON DELETE CASCADE,
  bill_id UUID NOT NULL REFERENCES bill_sessions(id) ON DELETE CASCADE,
  sort_order INT NOT NULL,
  PRIMARY KEY (tab_id, bill_id),
  UNIQUE (tab_id, sort_order)
);
CREATE INDEX idx_tab_bills_bill ON tab_bills(bill_id);

CREATE TABLE tab_people (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  tab_id UUID NOT NULL REFERENCES tabs(id) ON DELETE CASCADE,
  name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 50),
  sort_order INT NOT NULL,
  UNIQUE (id, tab_id),
  UNIQUE (tab_id, sort_order)
);

CREATE TABLE tab_person_mappings (
  tab_id UUID NOT NULL,
  bill_id UUID NOT NULL,
  person_id UUID NOT NULL,
  tab_person_id UUID NOT NULL,
  PRIMARY KEY (tab_id, person_id),
  FOREIGN KEY (tab_id, bill_id) REFERENCES tab_bills(tab_id, bill_id) ON DELETE CASCADE,
  FOREIGN KEY (person_id, bill_id) REFERENCES people(id, session_id) ON DELETE CASCADE,
  FOREIGN KEY (tab_person_id, tab_id) REFERENCES tab_people(id, tab_id) ON DELETE CASCADE
);
