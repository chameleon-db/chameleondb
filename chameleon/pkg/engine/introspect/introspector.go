package introspect

import (
	"context"
	"fmt"
	"strings"
)

// DatabaseType identifies the database engine
type DatabaseType string

const (
	PostgreSQL DatabaseType = "postgresql"
	MySQL      DatabaseType = "mysql"
	SQLite     DatabaseType = "sqlite"
	Unknown    DatabaseType = "unknown"
)

// ColumnInfo represents a column
type ColumnInfo struct {
	Position   int
	Generated  bool
	Name       string
	Type       string // DB-specific type (e.g., "varchar", "integer")
	Nullable   bool
	PrimaryKey bool
	Unique     bool
	DefaultVal *string
	ForeignKey *ForeignKeyInfo
}

// ForeignKeyInfo represents a foreign key constraint
type ForeignKeyInfo struct {
	Columns           []string `json:"columns"`
	ReferencedColumns []string `json:"referenced_columns"`
	OnDelete          *string  `json:"on_delete"`
	OnUpdate          *string  `json:"on_update"`
	ReferencedTable   string   `json:"referenced_table"`
	ReferencedColumn  string   `json:"-"`
	ConstraintName    string   `json:"-"`
}

// TableInfo represents a table structure
type TableInfo struct {
	Name        string
	Columns     []ColumnInfo
	PrimaryKey  []string
	Unique      [][]string
	ForeignKeys []ForeignKeyInfo
	Unsupported []Unsupported
}

// Introspector is the interface all DB engines must implement
type Introspector interface {
	// Detect confirms this is the right DB type
	Detect(ctx context.Context) (bool, error)

	// ListTables returns all user-defined tables
	ListTables(ctx context.Context) ([]string, error)

	// InspectTable returns detailed structure
	InspectTable(ctx context.Context, tableName string) (*TableInfo, error)

	// GetAllTables returns complete schema
	GetAllTables(ctx context.Context) ([]TableInfo, error)

	// Close closes the connection
	Close() error
}

// NewIntrospector creates the right introspector for a connection string
func NewIntrospector(ctx context.Context, connStr string) (Introspector, error) {
	normalizedConn := strings.TrimSpace(connStr)
	if normalizedConn == "" {
		return nil, fmt.Errorf("connection string is required")
	}

	// Try to detect DB type from connection string
	dbType := detectFromConnString(normalizedConn)

	switch dbType {
	case PostgreSQL:
		return newPostgresIntrospector(ctx, normalizedConn)
	case MySQL:
		return nil, fmt.Errorf("MySQL support coming in v0.2")
	case SQLite:
		return nil, fmt.Errorf("SQLite support coming in v0.2")
	default:
		return nil, fmt.Errorf("unsupported database connection scheme")
	}
}

// detectFromConnString identifies DB type from connection string
func detectFromConnString(connStr string) DatabaseType {
	normalized := strings.ToLower(strings.TrimSpace(connStr))

	if strings.HasPrefix(normalized, "postgresql://") || strings.HasPrefix(normalized, "postgres://") {
		return PostgreSQL
	}
	if isLikelyPostgresDSN(normalized) {
		return PostgreSQL
	}
	if strings.HasPrefix(normalized, "mysql://") {
		return MySQL
	}
	if strings.HasPrefix(normalized, "sqlite://") || strings.HasPrefix(normalized, "file:") {
		return SQLite
	}

	return Unknown
}

func isLikelyPostgresDSN(connStr string) bool {
	if !strings.Contains(connStr, "=") {
		return false
	}

	return strings.Contains(connStr, "host=") ||
		strings.Contains(connStr, "dbname=") ||
		strings.Contains(connStr, "user=")
}
