package introspect

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type postgresIntrospector struct {
	conn *pgx.Conn
}

func newPostgresIntrospector(ctx context.Context, connStr string) (Introspector, error) {
	conn, err := pgx.Connect(ctx, connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to PostgreSQL: %w", err)
	}

	return &postgresIntrospector{conn: conn}, nil
}

func (pi *postgresIntrospector) Detect(ctx context.Context) (bool, error) {
	var version string
	err := pi.conn.QueryRow(ctx, "SELECT version()").Scan(&version)
	return err == nil, err
}

// Unsupported describes an object outside the supported storage projection.
type Unsupported struct {
	Construct string `json:"construct"`
	Detail    string `json:"detail"`
	Path      string `json:"path"`
}

const publicTables = ` FROM pg_class t JOIN pg_namespace n ON n.oid=t.relnamespace
 WHERE n.nspname='public' AND t.relkind IN ('r','p') AND NOT t.relispartition `

func (pi *postgresIntrospector) ListTables(ctx context.Context) ([]string, error) {
	rows, err := pi.conn.Query(ctx, `SELECT t.relname`+publicTables+`ORDER BY t.relname COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (pi *postgresIntrospector) InspectTable(ctx context.Context, name string) (*TableInfo, error) {
	tables, err := readTables(ctx, pi.conn, &name)
	if err != nil {
		return nil, err
	}
	if len(tables) == 0 {
		return nil, fmt.Errorf("public table %q not found", name)
	}
	return &tables[0], nil
}

func (pi *postgresIntrospector) GetAllTables(ctx context.Context) ([]TableInfo, error) {
	return ReadCatalog(ctx, pi.conn)
}

// ReadCatalog reads the public schema in a single consistent snapshot.
func ReadCatalog(ctx context.Context, conn *pgx.Conn) ([]TableInfo, error) {
	return readTables(ctx, conn, nil)
}

func readTables(ctx context.Context, conn *pgx.Conn, name *string) ([]TableInfo, error) {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Ensure deparsed built-ins are unqualified and user functions stay qualified.
	if _, err = tx.Exec(ctx, "SET LOCAL search_path = pg_catalog"); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT t.relname, t.relkind = 'p'`+publicTables+` AND ($1::text IS NULL OR t.relname=$1) ORDER BY t.relname COLLATE "C"`, name)
	if err != nil {
		return nil, err
	}
	type relation struct {
		Name        string
		Partitioned bool
	}
	relations, err := pgx.CollectRows(rows, pgx.RowToStructByPos[relation])
	if err != nil {
		return nil, err
	}
	names := make([]string, len(relations))
	tables := make([]TableInfo, len(relations))
	byName := make(map[string]*TableInfo, len(relations))
	for i, r := range relations {
		names[i] = r.Name
		tables[i] = TableInfo{Name: r.Name, PrimaryKey: []string{}, Unique: [][]string{}, ForeignKeys: []ForeignKeyInfo{}, Unsupported: []Unsupported{}}
		if r.Partitioned {
			tables[i].Unsupported = append(tables[i].Unsupported, Unsupported{
				Construct: "partitioned_table",
				Detail:    "Partitioning is not represented in the generated schema",
				Path:      r.Name,
			})
		}
		byName[r.Name] = &tables[i]
	}
	if err := readColumns(ctx, tx, names, byName); err != nil {
		return nil, err
	}
	if err := readConstraints(ctx, tx, names, byName); err != nil {
		return nil, err
	}
	return tables, tx.Commit(ctx)
}

func readColumns(ctx context.Context, tx pgx.Tx, names []string, tables map[string]*TableInfo) error {
	rows, err := tx.Query(ctx, `
 SELECT t.relname,a.attnum,a.attname,format_type(a.atttypid,a.atttypmod),
        NOT a.attnotnull, pg_get_expr(d.adbin,d.adrelid),a.attidentity::text,a.attgenerated::text
 FROM pg_class t JOIN pg_attribute a ON a.attrelid=t.oid
 LEFT JOIN pg_attrdef d ON d.adrelid=t.oid AND d.adnum=a.attnum
 WHERE t.relnamespace='public'::regnamespace AND t.relname=ANY($1::text[])
 AND a.attnum>0 AND NOT a.attisdropped ORDER BY t.oid,a.attnum`, names)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n, identity, generated string
		var c ColumnInfo
		if err := rows.Scan(&n, &c.Position, &c.Name, &c.Type, &c.Nullable, &c.DefaultVal, &identity, &generated); err != nil {
			return err
		}
		t := tables[n]
		if identity != "" || generated != "" {
			c.Generated = true
		}
		t.Columns = append(t.Columns, c)
	}
	return rows.Err()
}

// Resolve each array independently in ordinality order. Joining two unnested
// arrays by constraint name would lose the pairing of composite keys.
const constraintsSQL = `
 SELECT t.relname,c.conname,c.contype::text,c.condeferrable,c.confmatchtype::text,
 c.confdeltype::text,c.confupdtype::text,coalesce(r.relname,''),coalesce(r.relnamespace=t.relnamespace,true),
 ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(num,pos)
 JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.num ORDER BY pos),
 ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY k(num,pos)
 JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum=k.num ORDER BY pos),
 ARRAY(SELECT a.attname::text FROM unnest(c.confdelsetcols) WITH ORDINALITY k(num,pos)
 JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.num ORDER BY pos)
 FROM pg_class t JOIN pg_constraint c ON c.conrelid=t.oid
 LEFT JOIN pg_class r ON r.oid=c.confrelid
 WHERE t.relnamespace='public'::regnamespace AND t.relname=ANY($1::text[])
 UNION ALL
 SELECT t.relname,i.relname,'partial',false,'','','','',true,'{}','{}','{}'
 FROM pg_index x JOIN pg_class t ON t.oid=x.indrelid JOIN pg_class i ON i.oid=x.indexrelid
 WHERE t.relnamespace='public'::regnamespace AND t.relname=ANY($1::text[]) AND x.indpred IS NOT NULL
 ORDER BY 1,2`

func readConstraints(ctx context.Context, tx pgx.Tx, names []string, tables map[string]*TableInfo) error {
	rows, err := tx.Query(ctx, constraintsSQL, names)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n, kind, match, del, upd string
		var deferred, local bool
		var subset []string
		var fk ForeignKeyInfo
		if err := rows.Scan(&n, &fk.ConstraintName, &kind, &deferred, &match, &del, &upd, &fk.ReferencedTable, &local, &fk.Columns, &fk.ReferencedColumns, &subset); err != nil {
			return err
		}
		t := tables[n]
		report := func(code, detail string) {
			t.Unsupported = append(t.Unsupported, Unsupported{code, detail, n + "." + fk.ConstraintName})
		}
		switch kind {
		case "p":
			t.PrimaryKey = fk.Columns
		case "u":
			t.Unique = append(t.Unique, fk.Columns)
		case "c":
			report("check_constraint", "Check constraint")
		case "x":
			report("exclusion_constraint", "Exclusion constraint")
		case "partial":
			report("partial_index", "Partial index")
		case "f":
			if !local {
				return fmt.Errorf("foreign key %q on %q references another schema", fk.ConstraintName, n)
			}
			fk.OnDelete = action(del)
			fk.OnUpdate = action(upd)
			if deferred {
				report("deferrable_foreign_key", "Deferrable foreign key")
			}
			if match == "f" {
				report("fk_match_full", "MATCH FULL")
			}
			if len(subset) > 0 && fk.OnDelete != nil {
				report("set_null_column_list", "ON DELETE "+strings.ToUpper(*fk.OnDelete)+" ("+strings.Join(subset, ", ")+")")
			}
			if deferred || match == "f" || len(subset) > 0 {
				continue
			}
			if len(fk.ReferencedColumns) == 1 {
				fk.ReferencedColumn = fk.ReferencedColumns[0]
			}
			t.ForeignKeys = append(t.ForeignKeys, fk)
		default:
			return fmt.Errorf("unsupported constraint %q on %q", fk.ConstraintName, n)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range tables {
		t.orderKeys()
	}
	return nil
}

func action(code string) *string {
	a := map[string]string{"c": "cascade", "r": "restrict", "n": "set null", "d": "set default"}[code]
	if a == "" {
		return nil
	}
	return &a
}

func (t *TableInfo) orderKeys() {
	slices.SortFunc(t.Unique, slices.Compare[[]string])
	slices.SortStableFunc(t.ForeignKeys, func(a, b ForeignKeyInfo) int { return slices.Compare(a.Columns, b.Columns) })
	// Retain the single-column API without splitting composite unique keys.
	for i := range t.Columns {
		c := &t.Columns[i]
		c.PrimaryKey = slices.Contains(t.PrimaryKey, c.Name)
		for _, key := range t.Unique {
			if len(key) == 1 && key[0] == c.Name {
				c.Unique = true
			}
		}
		for j := range t.ForeignKeys {
			fk := &t.ForeignKeys[j]
			if len(fk.Columns) == 1 && fk.Columns[0] == c.Name {
				c.ForeignKey = fk
				break
			}
		}
	}
}

func (pi *postgresIntrospector) Close() error { return pi.conn.Close(context.Background()) }
