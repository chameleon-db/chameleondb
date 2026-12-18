package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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
			sql := preview.Data["sql"].(string)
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
		{"self", `entity Category { id: int primary, parent_id: int nullable, parent: Category, }`, "CREATE TABLE categories (id bigint primary key, parent_id bigint)", `table "categories" exists without constraint "categories_parent_id_fkey"; not altered`, ""},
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

func TestDDLPrintedScriptInPSQL(t *testing.T) {
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("psql not installed")
	}
	p := newCLIProject(t)
	p.writeSchema(ddlSchema(t, "cycle"))
	sql := p.want(p.run(nil, "migrate", "--dry-run", "--json"), 0).Data["sql"].(string)
	cfg := testConfig()
	cmd := exec.CommandContext(t.Context(), "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1")
	cmd.Env = []string{"PGHOST=" + cfg.Host, "PGPORT=" + strconv.Itoa(cfg.Port), "PGUSER=" + cfg.User, "PGPASSWORD=" + cfg.Password, "PGDATABASE=" + cfg.Database}
	cmd.Stdin = strings.NewReader(sql + "\n" + sql + "\n")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	require.NotContains(t, string(output), "not altered")
	var notices []string
	c := ddlConnection(t, &notices)
	require.Len(t, ddlKeys(t, c), 4)
}
