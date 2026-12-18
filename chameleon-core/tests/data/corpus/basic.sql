-- Physical schema of examples/basic_schema.cham, including arrays and defaults.
CREATE TABLE users (
    id UUID PRIMARY KEY,
    email VARCHAR NOT NULL UNIQUE,
    name VARCHAR NOT NULL,
    age BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    session VARCHAR NOT NULL,
    monthly_spent NUMERIC NOT NULL
);
CREATE TABLE orders (
    id UUID PRIMARY KEY,
    total NUMERIC NOT NULL,
    status VARCHAR NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    user_id UUID NOT NULL REFERENCES users(id)
);
CREATE TABLE order_items (
    id UUID PRIMARY KEY,
    quantity BIGINT NOT NULL,
    price NUMERIC NOT NULL,
    order_id UUID NOT NULL REFERENCES orders(id)
);
CREATE TABLE products (
    id UUID PRIMARY KEY,
    name VARCHAR NOT NULL,
    price NUMERIC NOT NULL,
    stock BIGINT NOT NULL,
    views_today BIGINT NOT NULL,
    monthly_sales NUMERIC NOT NULL,
    tags VARCHAR[] NOT NULL
);
