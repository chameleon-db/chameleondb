-- A table that ChameleonDB did not create (E1-12 round-trip experiment).
-- It uses PostgreSQL features outside the canonical subset, to measure what
-- the introspection -> .cham path keeps and what it loses.
CREATE TABLE canon_foreign_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code VARCHAR(50) NOT NULL,
    small SMALLINT NOT NULL DEFAULT 1,
    happened_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    day DATE,
    amount NUMERIC(10, 2) CHECK (amount >= 0),
    payload JSONB,
    UNIQUE (code, day)
);
CREATE INDEX canon_foreign_events_day_idx ON canon_foreign_events (day);
