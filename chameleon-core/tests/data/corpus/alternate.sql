-- A foreign key targets a unique column other than the primary key.
CREATE TABLE country (id BIGINT PRIMARY KEY, code VARCHAR NOT NULL UNIQUE);
CREATE TABLE city (
    id BIGINT PRIMARY KEY,
    country_code VARCHAR NOT NULL REFERENCES country(code) ON DELETE RESTRICT ON UPDATE CASCADE
);
