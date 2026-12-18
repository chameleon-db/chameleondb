DO $chm$
DECLARE
    chm_path text := pg_catalog.current_setting('search_path');
BEGIN
PERFORM pg_catalog.set_config('search_path', pg_catalog.format('%I, pg_temp', pg_catalog.current_schema()), true);

CREATE TABLE IF NOT EXISTS "Order" (
    "Number" BIGINT NOT NULL,
    "tenant" BIGINT NOT NULL,
    PRIMARY KEY ("tenant", "Number"),
    UNIQUE ("Number", "tenant")
);

CREATE TABLE IF NOT EXISTS "item" (
    "id" UUID PRIMARY KEY,
    "Código" BIGINT,
    "fifth" BIGINT,
    "fourth" BIGINT,
    "second" BIGINT,
    "tenant" BIGINT,
    "third" BIGINT,
    CONSTRAINT "item_Código_tenant_fkey" FOREIGN KEY ("Código", "tenant") REFERENCES "Order"("Number", "tenant") ON DELETE CASCADE ON UPDATE RESTRICT,
    CONSTRAINT "item_fourth_fifth_fkey" FOREIGN KEY ("fourth", "fifth") REFERENCES "Order"("tenant", "Number") ON DELETE NO ACTION,
    CONSTRAINT "item_second_third_fkey" FOREIGN KEY ("second", "third") REFERENCES "Order"("tenant", "Number") ON DELETE SET NULL ON UPDATE SET DEFAULT
);


PERFORM pg_catalog.set_config('search_path', chm_path, true);
END;
$chm$;
