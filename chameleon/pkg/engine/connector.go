package engine

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ConnectorConfig holds PostgreSQL connection settings
type ConnectorConfig struct {
	Host     string
	Port     int
	Database string
	User     string
	Password string
	// SSLMode is the PostgreSQL sslmode: disable, allow, prefer, require,
	// verify-ca or verify-full. Empty leaves the driver default (prefer: use
	// TLS when the server offers it, without verifying the certificate, and
	// fall back to plain text). Use verify-full for a database you reach over
	// a network you do not control.
	SSLMode string
	// Params holds the other connection parameters of the URL (for example
	// sslrootcert, sslcert, sslkey, connect_timeout, application_name) in
	// query form, sorted by name: "application_name=app&connect_timeout=5".
	// It is a string, not a map, so that ConnectorConfig stays comparable.
	Params string
	// Pool settings
	MaxConns    int32
	MinConns    int32
	MaxIdleTime time.Duration
}

// DefaultConfig returns sensible defaults
func DefaultConfig() ConnectorConfig {
	return ConnectorConfig{
		Host:        "localhost",
		Port:        5432,
		Database:    "chameleon",
		User:        "postgres",
		Password:    "",
		MaxConns:    10,
		MinConns:    2,
		MaxIdleTime: 5 * time.Minute,
	}
}

// ConnectionString builds the pgx connection string (key=value form). Values
// with spaces, quotes or backslashes are quoted, so a password such as
// "pa ss'word" reaches the server as written.
func (c ConnectorConfig) ConnectionString() string {
	parts := []string{
		"host=" + dsnValue(c.Host),
		"port=" + strconv.Itoa(c.Port),
		"dbname=" + dsnValue(c.Database),
		"user=" + dsnValue(c.User),
		"password=" + dsnValue(c.Password),
	}
	if c.SSLMode != "" {
		parts = append(parts, "sslmode="+dsnValue(c.SSLMode))
	}
	if extra, err := url.ParseQuery(c.Params); err == nil {
		keys := make([]string, 0, len(extra))
		for k := range extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+"="+dsnValue(extra[k][len(extra[k])-1]))
		}
	}
	return strings.Join(parts, " ")
}

// dsnValue quotes a value of a key=value connection string when it needs it.
func dsnValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " '\\\t\n\r") {
		return v
	}
	v = strings.ReplaceAll(v, "\\", "\\\\")
	v = strings.ReplaceAll(v, "'", "\\'")
	return "'" + v + "'"
}

// validSSLModes are the values PostgreSQL accepts for sslmode.
var validSSLModes = map[string]bool{
	"disable": true, "allow": true, "prefer": true,
	"require": true, "verify-ca": true, "verify-full": true,
}

// Connector manages the PostgreSQL connection pool
type Connector struct {
	pool   *pgxpool.Pool
	config ConnectorConfig
}

// NewConnector creates a new connector (does not connect yet)
func NewConnector(config ConnectorConfig) *Connector {
	return &Connector{config: config}
}

// Connect establishes the connection pool
func (c *Connector) Connect(ctx context.Context) error {
	poolConfig, err := pgxpool.ParseConfig(c.config.ConnectionString())
	if err != nil {
		return fmt.Errorf("invalid connection config: %w", err)
	}

	poolConfig.MaxConns = c.config.MaxConns
	poolConfig.MinConns = c.config.MinConns
	poolConfig.MaxConnIdleTime = c.config.MaxIdleTime

	pool, err := pgxpool.New(ctx, poolConfig.ConnString())
	if err != nil {
		return fmt.Errorf("failed to connect to PostgreSQL: %w", err)
	}

	c.pool = pool
	return nil
}

// Pool returns the underlying connection pool
// Returns nil if not connected
func (c *Connector) Pool() *pgxpool.Pool {
	return c.pool
}

// IsConnected returns true if the pool is active
func (c *Connector) IsConnected() bool {
	return c.pool != nil
}

// Ping verifies the connection is alive
func (c *Connector) Ping(ctx context.Context) error {
	if !c.IsConnected() {
		return fmt.Errorf("not connected")
	}
	return c.pool.Ping(ctx)
}

// Close closes the connection pool
func (c *Connector) Close() {
	if c.pool != nil {
		c.pool.Close()
		c.pool = nil
	}
}

// ParseConnectionString parses a PostgreSQL connection URL
// Format: postgresql://user:password@host:port/dbname?sslmode=verify-full
// or: postgres://user:password@host:port/dbname
func ParseConnectionString(connStr string) (ConnectorConfig, error) {
	parsed, err := url.Parse(connStr)
	if err != nil {
		return ConnectorConfig{}, fmt.Errorf("invalid connection string: %w", err)
	}

	if parsed.Scheme != "postgresql" && parsed.Scheme != "postgres" {
		return ConnectorConfig{}, fmt.Errorf("unsupported scheme: %s (expected postgresql or postgres)", parsed.Scheme)
	}

	config := DefaultConfig()

	// Host
	config.Host = parsed.Hostname()
	if config.Host == "" {
		config.Host = "localhost"
	}

	// Port
	if portStr := parsed.Port(); portStr != "" {
		port, err := strconv.Atoi(portStr)
		if err != nil {
			return ConnectorConfig{}, fmt.Errorf("invalid port: %w", err)
		}
		config.Port = port
	}

	// Database
	if parsed.Path != "" && parsed.Path != "/" {
		config.Database = parsed.Path[1:] // Remove leading slash
	}

	// User
	if parsed.User != nil {
		config.User = parsed.User.Username()
		password, ok := parsed.User.Password()
		if ok {
			config.Password = password
		}
	}

	// Query parameters: sslmode is checked, the rest is passed on to the driver.
	query := parsed.Query()
	if values := query["sslmode"]; len(values) > 0 {
		value := values[len(values)-1]
		if !validSSLModes[value] {
			return ConnectorConfig{}, fmt.Errorf("invalid sslmode %q (expected disable, allow, prefer, require, verify-ca or verify-full)", value)
		}
		config.SSLMode = value
		delete(query, "sslmode")
	}
	config.Params = query.Encode() // sorted by name; empty when there is none

	return config, nil
}

// Query executes a SQL query and returns rows
func (c *Connector) Query(ctx context.Context, sql string) ([]map[string]interface{}, error) {
	if !c.IsConnected() {
		return nil, fmt.Errorf("not connected to database")
	}

	rows, err := c.pool.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []map[string]interface{}
	columns := rows.FieldDescriptions()

	for rows.Next() {
		values, err := RowValues(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan row: %w", err)
		}

		row := make(map[string]interface{})
		for i, col := range columns {
			row[col.Name] = values[i]
		}
		result = append(result, row)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return result, nil
}
