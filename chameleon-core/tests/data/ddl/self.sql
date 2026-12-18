DO $_chm$
DECLARE
    chm_path text := pg_catalog.current_setting('search_path');
    chm_new_0 boolean := pg_catalog.to_regclass(pg_catalog.format('%I.%I', pg_catalog.current_schema(), E'O''Brien $chm$')) IS NULL;
BEGIN
PERFORM pg_catalog.set_config('search_path', pg_catalog.format('%I, pg_temp', pg_catalog.current_schema()), true);

IF chm_new_0 THEN
CREATE TABLE "O'Brien $chm$" (
    "id" BIGINT PRIMARY KEY,
    "Parent ID" BIGINT
);
END IF;

IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint WHERE conrelid = pg_catalog.to_regclass(pg_catalog.format('%I.%I', pg_catalog.current_schema(), E'O''Brien $chm$')) AND conname = E'O''Brien $chm$_Parent ID_fkey') THEN
    IF chm_new_0 THEN
        ALTER TABLE "O'Brien $chm$" ADD CONSTRAINT "O'Brien $chm$_Parent ID_fkey" FOREIGN KEY ("Parent ID") REFERENCES "O'Brien $chm$"("id") ON DELETE SET NULL;
    ELSE
        RAISE NOTICE USING ERRCODE = 'CH001', MESSAGE = E'table "O''Brien $chm$" exists without constraint "O''Brien $chm$_Parent ID_fkey"; not altered';
    END IF;
END IF;
PERFORM pg_catalog.set_config('search_path', chm_path, true);
END;
$_chm$;
