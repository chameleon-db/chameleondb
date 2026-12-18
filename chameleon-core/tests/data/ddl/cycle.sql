DO $chm$
DECLARE
    chm_path text := pg_catalog.current_setting('search_path');
    chm_new_0 boolean := pg_catalog.to_regclass(pg_catalog.format('%I.%I', pg_catalog.current_schema(), E'beta')) IS NULL;
BEGIN
PERFORM pg_catalog.set_config('search_path', pg_catalog.format('%I, pg_temp', pg_catalog.current_schema()), true);

IF chm_new_0 THEN
CREATE TABLE "beta" (
    "id" BIGINT PRIMARY KEY,
    "alpha_id" BIGINT NOT NULL
);
END IF;

CREATE TABLE IF NOT EXISTS "alpha" (
    "id" BIGINT PRIMARY KEY,
    "beta_id" BIGINT,
    CONSTRAINT "alpha_beta_id_fkey" FOREIGN KEY ("beta_id") REFERENCES "beta"("id")
);

IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint WHERE conrelid = pg_catalog.to_regclass(pg_catalog.format('%I.%I', pg_catalog.current_schema(), E'beta')) AND conname = E'beta_alpha_id_fkey') THEN
    IF chm_new_0 THEN
        ALTER TABLE "beta" ADD CONSTRAINT "beta_alpha_id_fkey" FOREIGN KEY ("alpha_id") REFERENCES "alpha"("id") ON DELETE CASCADE;
    ELSE
        RAISE NOTICE USING ERRCODE = 'CH001', MESSAGE = E'table "beta" exists without constraint "beta_alpha_id_fkey"; not altered';
    END IF;
END IF;
PERFORM pg_catalog.set_config('search_path', chm_path, true);
END;
$chm$;
