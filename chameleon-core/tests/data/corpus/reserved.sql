-- Reserved SQL identifiers and explicit default action.
CREATE TABLE "user" (id BIGINT PRIMARY KEY, "group" VARCHAR);
CREATE TABLE "order" (id BIGINT PRIMARY KEY, user_id BIGINT REFERENCES "user"(id) ON DELETE NO ACTION);
