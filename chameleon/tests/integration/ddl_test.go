package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func ddlConnection(t *testing.T, notices *[]string) *pgx.Conn {
	t.Helper()
	cfg, err := pgx.ParseConfig(testConfig().ConnectionString())
	require.NoError(t, err)
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) {
		if n.Code == "CH001" {
			*notices = append(*notices, n.Message)
		}
	}
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func ddlSchema(t *testing.T, name string) string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "chameleon-core", "tests", "data", "ddl", name+".cham"))
	require.NoError(t, err)
	return string(source)
}

func applyDDL(t *testing.T, p *cliProject) cliEnvelope {
	t.Helper()
	return p.want(p.run([]string{"CHAMELEON_MODE_PASSWORD=" + cliModePassword}, "migrate", "--apply", "--json", "--no-input", "--set-mode", "standard"), 0)
}

// Comparing catalog OIDs also detects a constraint being replaced on rerun.
func ddlKeys(t *testing.T, c *pgx.Conn) []string {
	t.Helper()
	rows, err := c.Query(t.Context(), `SELECT oid::text || ':' || conname || ':' || pg_get_constraintdef(oid) FROM pg_constraint WHERE connamespace='public'::regnamespace ORDER BY oid`)
	require.NoError(t, err)
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return keys
}

func TestDDLPreviewAndApply(t *testing.T) {
	for name, count := range map[string]int{"ordered": 6, "cycle": 4, "self": 2} {
		t.Run(name, func(t *testing.T) {
			p := newCLIProject(t)
			p.writeSchema(ddlSchema(t, name))
			var notices []string
			c := ddlConnection(t, &notices)
			preview := p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0)
			require.Equal(t, 1, preview.SchemaVersion)
			require.NotContains(t, preview.Data, "statements")
			require.NotContains(t, preview.Data, "differences")
			sql := preview.Data["sql"].(string)
			if name == "cycle" {
				require.True(t, strings.HasPrefix(sql, "DO $"))
				require.Equal(t, 1, strings.Count(sql, "ALTER TABLE"))
			} else {
				require.True(t, strings.HasPrefix(sql, "CREATE TABLE IF NOT EXISTS"))
				require.NotContains(t, sql, "DO ")
				require.NotContains(t, sql, "ALTER ")
			}
			require.Empty(t, ddlKeys(t, c))
			applied := applyDDL(t, p)
			require.Equal(t, sql, applied.Data["sql"])
			require.Empty(t, applied.Data["differences"])
			initial := ddlKeys(t, c)
			require.Len(t, initial, count)
			if name == "ordered" {
				for _, part := range []string{"ON DELETE CASCADE", "ON UPDATE RESTRICT", "ON DELETE SET NULL", "ON UPDATE SET DEFAULT", `UNIQUE ("Number", tenant)`, `FOREIGN KEY ("Código", tenant)`} {
					require.Contains(t, strings.Join(initial, "\n"), part)
				}
			}
			for i := 0; i < 2; i++ {
				_, err := c.Exec(t.Context(), sql)
				require.NoError(t, err)
				require.Equal(t, initial, ddlKeys(t, c))
			}
			require.Empty(t, notices)
		})
	}
}

func TestDDLPreexisting(t *testing.T) {
	for _, tc := range []struct{ name, source, existing, difference, want string }{
		{"self", `entity Category { id: int primary, parent_id: int nullable, parent: Category, }`, "CREATE TABLE categories (id bigint primary key, parent_id bigint)", "", ""},
		{"old deferred owner", ddlSchema(t, "cycle"), "CREATE TABLE beta (id bigint primary key, alpha_id bigint)", `table "beta" exists without constraint "beta_alpha_id_fkey"; not altered`, "alpha_beta_id_fkey"},
		{"new deferred owner", ddlSchema(t, "cycle"), "CREATE TABLE alpha (id bigint primary key, beta_id bigint)", "", "beta_alpha_id_fkey"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newCLIProject(t)
			p.writeSchema(tc.source)
			var notices []string
			c := ddlConnection(t, &notices)
			_, err := c.Exec(t.Context(), tc.existing)
			require.NoError(t, err)
			before := ddlKeys(t, c)
			report := applyDDL(t, p)
			after := ddlKeys(t, c)
			require.Subset(t, after, before)
			if tc.want == "" {
				require.Equal(t, before, after)
			} else {
				require.Len(t, after, 3)
				require.Contains(t, strings.Join(after, "\n"), tc.want)
			}
			if tc.difference != "" {
				require.Equal(t, []any{tc.difference}, report.Data["differences"])
			} else {
				require.Empty(t, report.Data["differences"])
			}
			_, err = c.Exec(t.Context(), report.Data["sql"].(string))
			require.NoError(t, err)
			require.Equal(t, after, ddlKeys(t, c))
			require.Equal(t, tc.difference, strings.Join(notices, "\n"))
		})
	}
}

func runDDLInPSQL(t *testing.T, sql string) string {
	t.Helper()
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("psql not installed")
	}
	cfg := testConfig()
	cmd := exec.CommandContext(t.Context(), "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1")
	cmd.Env = []string{"PGHOST=" + cfg.Host, "PGPORT=" + strconv.Itoa(cfg.Port), "PGUSER=" + cfg.User, "PGPASSWORD=" + cfg.Password, "PGDATABASE=" + cfg.Database}
	cmd.Stdin = strings.NewReader(sql + "\n")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	return string(output)
}

func TestDDLPrintedScriptInPSQL(t *testing.T) {
	for name, count := range map[string]int{"ordered": 6, "cycle": 4, "self": 2} {
		t.Run(name, func(t *testing.T) {
			p := newCLIProject(t)
			p.writeSchema(ddlSchema(t, name))
			sql := p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0).Data["sql"].(string)
			if name == "ordered" {
				require.True(t, strings.HasPrefix(sql, "CREATE TABLE IF NOT EXISTS "))
				require.NotContains(t, sql, "DO ")
				require.NotContains(t, sql, "ALTER ")
				require.Contains(t, sql, "FOREIGN KEY")
			} else {
				require.True(t, strings.HasPrefix(sql, "DO $"))
				require.Contains(t, sql, "ALTER TABLE")
			}
			var notices []string
			c := ddlConnection(t, &notices)
			require.NotContains(t, runDDLInPSQL(t, sql), "not altered")
			before := ddlKeys(t, c)
			require.Len(t, before, count)
			require.NotContains(t, runDDLInPSQL(t, sql), "not altered")
			require.Equal(t, before, ddlKeys(t, c))
		})
	}
}

// Exercise the actions against real rows, including the rejected operation.
func TestDDLActionEffects(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(`naming exact;
 entity Owner { code: int primary, }
 entity Child {
     id: int primary,
     keeper: int nullable, required: Owner via keeper on delete restrict,
     optional: int nullable, link: Owner via optional on delete set null,
     dependent: int nullable, parent: Owner via dependent on delete cascade,
     substitute: int default 0, fallback: Owner via substitute on delete set default,
 }`)
	applyDDL(t, p)
	var notices []string
	c := ddlConnection(t, &notices)
	ctx := t.Context()
	_, err := c.Exec(ctx, `INSERT INTO owner VALUES (0),(1),(2),(3),(4);
 INSERT INTO child (id, keeper, optional, dependent, substitute)
 VALUES (1,1,2,NULL,4), (2,NULL,NULL,3,0)`)
	require.NoError(t, err)
	_, err = c.Exec(ctx, "DELETE FROM owner WHERE code = $1", 1)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23503", pgErr.Code)
	_, err = c.Exec(ctx, "DELETE FROM owner WHERE code IN (2,3,4)")
	require.NoError(t, err)
	var remaining []int64
	rows, err := c.Query(ctx, "SELECT id FROM child WHERE keeper=1 AND optional IS NULL AND substitute=0")
	require.NoError(t, err)
	remaining, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	require.NoError(t, err)
	require.Equal(t, []int64{1}, remaining)
	var count int
	require.NoError(t, c.QueryRow(ctx, "SELECT count(*) FROM child").Scan(&count))
	require.Equal(t, 1, count)
}

func TestDDLFailureLeavesNoPartialCreation(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema(ddlSchema(t, "cycle"))
	var notices []string
	c := ddlConnection(t, &notices)
	ctx := t.Context()
	// An existing target lacks the referenced key. The deferred ADD must fail.
	_, err := c.Exec(ctx, "CREATE TABLE alpha (other bigint primary key)")
	require.NoError(t, err)
	before := ddlKeys(t, c)
	sql := p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0).Data["sql"].(string)
	_, err = c.Exec(ctx, sql)
	require.Error(t, err)
	require.False(t, tableExists(t, "beta"))
	require.Equal(t, before, ddlKeys(t, c))
}

func TestDDLPhysicalNames(t *testing.T) {
	for _, shape := range []string{"cycle", "self"} {
		for _, size := range []string{"compact", "63bytes"} {
			name := func(prefix string) string {
				s := prefix + "\\O'Brien $ $$ $chm$\nÑ"
				if size == "63bytes" {
					s += strings.Repeat("x", 63-len(s))
				}
				return s
			}
			table, column := name("z"), name("f")
			source := ddlSchema(t, shape)
			count := 2
			if shape == "cycle" {
				count = 4
				source = strings.Replace(source, "entity Beta", "@table("+strconv.Quote(table)+") entity Beta", 1)
				source = strings.Replace(source, "alpha_id: int,", "alpha_id: int @column("+strconv.Quote(column)+"),", 1)
			} else {
				source = strings.Replace(source, `"O'Brien $chm$"`, strconv.Quote(table), 1)
				source = strings.Replace(source, `"Parent ID"`, strconv.Quote(column), 1)
			}
			for _, path := range []string{"cli", "psql"} {
				t.Run(shape+"/"+size+"/"+path, func(t *testing.T) {
					checkPhysicalNames(t, path, source, table, column, count, shape == "cycle")
				})
			}
		}
	}
}

func checkPhysicalNames(t *testing.T, path, source, table, column string, count int, deferred bool) {
	p := newCLIProject(t)
	p.writeSchema(source)
	var notices []string
	c := ddlConnection(t, &notices)
	ctx := t.Context()
	require.Equal(t, "on", c.PgConn().ParameterStatus("standard_conforming_strings"))
	sql := p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0).Data["sql"].(string)
	if path == "psql" {
		preview := p.run(nil, "migrate", "--dry-run")
		require.Zero(t, preview.exit)
		require.Contains(t, preview.stdout, sql)
		t.Logf("PostgreSQL %s, standard_conforming_strings=on", c.PgConn().ParameterStatus("server_version"))
	}
	run := func() {
		if path == "cli" {
			require.NotContains(t, applyDDL(t, p).Data, "differences")
		} else {
			require.NotContains(t, runDDLInPSQL(t, sql), "not altered")
		}
	}
	run()
	initial := ddlKeys(t, c)
	require.Len(t, initial, count)
	var key string
	err := c.QueryRow(ctx, `SELECT k.conname FROM pg_constraint k
		JOIN pg_class r ON r.oid=k.conrelid
		JOIN pg_attribute a ON a.attrelid=r.oid AND a.attnum=k.conkey[1]
		WHERE r.relnamespace='public'::regnamespace AND r.relname=$1
		AND a.attname=$2 AND k.contype='f'`, table, column).Scan(&key)
	require.NoError(t, err)
	if len(table) < 63 {
		require.Equal(t, table+"_"+column+"_fkey", key)
	} else {
		require.Len(t, key, 63)
	}
	run()
	// Replay even when the CLI short-circuits on the vault digest.
	_, err = c.Exec(ctx, sql)
	require.NoError(t, err)
	require.Empty(t, notices)
	require.Equal(t, initial, ddlKeys(t, c))
	if path == "cli" {
		return
	}

	// The CLI has no vault entry after psql. Only deferred constraints
	// get a name check when their owner already exists.
	quoted := pgx.Identifier{table}.Sanitize()
	quotedKey := pgx.Identifier{key}.Sanitize()
	_, err = c.Exec(ctx, "ALTER TABLE "+quoted+" RENAME CONSTRAINT "+quotedKey+" TO alternate_fk")
	require.NoError(t, err)
	before := ddlKeys(t, c)
	report := applyDDL(t, p)
	output := runDDLInPSQL(t, sql)
	if deferred {
		message := "table " + quoted + " exists without constraint " + quotedKey + "; not altered"
		require.Equal(t, []any{message}, report.Data["differences"])
		require.Contains(t, output, "exists without constraint")
	} else {
		require.Empty(t, report.Data["differences"])
		require.NotContains(t, output, "exists without constraint")
	}
	require.Equal(t, before, ddlKeys(t, c))
}

func TestDDLFoldedColumn(t *testing.T) {
	p := newCLIProject(t)
	p.writeSchema("entity Widget { id: int primary, displayName: string, }")
	var notices []string
	c := ddlConnection(t, &notices)
	ctx := t.Context()
	_, err := c.Exec(ctx, `CREATE TABLE widgets (id bigint primary key, displayName text NOT NULL);
		INSERT INTO widgets VALUES (1, 'original')`)
	require.NoError(t, err)
	applyDDL(t, p)
	e, err := engine.NewEngineAt(p.dir)
	require.NoError(t, err)
	defer e.Close()
	require.NoError(t, e.Connect(ctx, testConfig()))
	result, err := e.Query("Widget").Select("displayName").Execute(ctx)
	require.ErrorContains(t, err, "displayName")
	require.ErrorContains(t, err, "42703")
	require.Nil(t, result)
	var value string
	require.NoError(t, c.QueryRow(ctx, "SELECT displayname FROM widgets WHERE id=1").Scan(&value))
	require.Equal(t, "original", value)
}
