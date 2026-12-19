-- Unsupported constraints and a partial index must be reported individually.
CREATE TABLE pairs (a BIGINT, b BIGINT, PRIMARY KEY (a, b));
CREATE TABLE samples (
    id BIGINT PRIMARY KEY,
    x BIGINT,
    y BIGINT,
    parent BIGINT,
    CONSTRAINT positive_x CHECK (x > 0),
    CONSTRAINT deferred_parent FOREIGN KEY (parent) REFERENCES samples(id) DEFERRABLE,
    CONSTRAINT full_pair FOREIGN KEY (x, y) REFERENCES pairs(a, b) MATCH FULL,
    CONSTRAINT clear_y FOREIGN KEY (x, y) REFERENCES pairs(a, b) ON DELETE SET NULL (y),
    CONSTRAINT reset_x FOREIGN KEY (x, y) REFERENCES pairs(a, b) ON DELETE SET DEFAULT (x),
    CONSTRAINT distinct_y EXCLUDE USING btree (y WITH =)
);
CREATE INDEX active_x ON samples (x) WHERE x IS NOT NULL;
