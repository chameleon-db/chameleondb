-- Slugs are unique within a tenant, never individually.
CREATE TABLE pages (
    id BIGINT PRIMARY KEY,
    tenant_id UUID NOT NULL,
    slug VARCHAR NOT NULL,
    UNIQUE (tenant_id, slug)
);
