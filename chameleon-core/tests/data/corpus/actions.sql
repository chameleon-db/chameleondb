-- SET DEFAULT uses the referencing column's default.
CREATE TABLE roles (id BIGINT PRIMARY KEY);
CREATE TABLE accounts (
    id BIGINT PRIMARY KEY,
    role_id BIGINT NOT NULL DEFAULT 1 REFERENCES roles(id) ON DELETE SET DEFAULT
);
