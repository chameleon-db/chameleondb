package integration

import (
	"context"
	"testing"
	"time"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
)

// usesTLS connects through the engine's connector with the given sslmode and
// reports whether the server sees an encrypted connection.
func usesTLS(t *testing.T, sslmode string) (bool, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := testConfig()
	cfg.SSLMode = sslmode
	cfg.MinConns = 0
	c := engine.NewConnector(cfg)
	if err := c.Connect(ctx); err != nil {
		return false, err
	}
	defer c.Close()
	if err := c.Ping(ctx); err != nil {
		return false, err
	}

	rows, err := c.Query(ctx, "SELECT ssl FROM pg_stat_ssl WHERE pid = pg_backend_pid()")
	if err != nil {
		t.Fatalf("pg_stat_ssl: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("pg_stat_ssl: want 1 row, got %d", len(rows))
	}
	return rows[0]["ssl"] == true, nil
}

// The sslmode of the connection string is applied: the connector used to force
// sslmode=disable and ignore the URL. The assertions depend on whether the test
// server offers TLS (the stock postgres Docker image does not; a packaged
// PostgreSQL usually does), and both cases check that the mode is honoured.
func TestConnectorHonoursSSLMode(t *testing.T) {
	skipIfNoDocker(t)

	ctx := context.Background()
	probe := engine.NewConnector(testConfig())
	if err := probe.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := probe.Query(ctx, "SHOW ssl")
	probe.Close()
	if err != nil || len(rows) != 1 {
		t.Fatalf("SHOW ssl: %v", err)
	}
	serverHasTLS := rows[0]["ssl"] == "on"

	plain, err := usesTLS(t, "disable")
	if err != nil || plain {
		t.Fatalf("sslmode=disable: want a plain connection, got tls=%v err=%v", plain, err)
	}

	encrypted, err := usesTLS(t, "require")
	if serverHasTLS {
		if err != nil || !encrypted {
			t.Fatalf("sslmode=require on a server with TLS: want an encrypted connection, got tls=%v err=%v", encrypted, err)
		}
		return
	}
	if err == nil {
		t.Fatal("sslmode=require on a server without TLS must fail, not fall back to plain text")
	}
}
