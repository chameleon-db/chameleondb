-- A nullable self-reference allows root categories.
CREATE TABLE categories (
    id BIGINT PRIMARY KEY,
    parent_id BIGINT REFERENCES categories(id) ON DELETE SET NULL
);
