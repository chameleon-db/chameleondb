CREATE TABLE IF NOT EXISTS "O'Brien $chm$" (
    "id" BIGINT PRIMARY KEY,
    "Parent ID" BIGINT,
    CONSTRAINT "O'Brien $chm$_Parent ID_fkey" FOREIGN KEY ("Parent ID") REFERENCES "O'Brien $chm$"("id") ON DELETE SET NULL
);
