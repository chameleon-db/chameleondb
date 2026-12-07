package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	if config.Host != "localhost" {
		t.Errorf("Expected host localhost, got %s", config.Host)
	}
	if config.Port != 5432 {
		t.Errorf("Expected port 5432, got %d", config.Port)
	}
	if config.MaxConns != 10 {
		t.Errorf("Expected max conns 10, got %d", config.MaxConns)
	}
}

func TestConnectionString(t *testing.T) {
	config := ConnectorConfig{
		Host:     "localhost",
		Port:     5432,
		Database: "chameleon",
		User:     "postgres",
		Password: "secret",
	}

	connStr := config.ConnectionString()

	assertContains(t, connStr, "host=localhost")
	assertContains(t, connStr, "port=5432")
	assertContains(t, connStr, "dbname=chameleon")
	assertContains(t, connStr, "user=postgres")
	assertContains(t, connStr, "password=secret")
	// No sslmode: the driver default (prefer) applies.
	if strings.Contains(connStr, "sslmode") {
		t.Errorf("zero SSLMode must leave sslmode out, got %q", connStr)
	}
}

func TestConnectionStringSSLModeAndParams(t *testing.T) {
	config := ConnectorConfig{
		Host: "db.example.com", Port: 5432, Database: "app", User: "u", Password: "p",
		SSLMode: "verify-full",
		Params:  "connect_timeout=7&application_name=my+app",
	}
	connStr := config.ConnectionString()
	assertContains(t, connStr, "sslmode=verify-full")
	assertContains(t, connStr, "connect_timeout=7")
	assertContains(t, connStr, "application_name='my app'")
	// Parameters are sorted, so the string is the same on every run.
	if connStr != config.ConnectionString() {
		t.Error("ConnectionString is not deterministic")
	}

	parsed, err := pgconn.ParseConfig(connStr)
	if err != nil {
		t.Fatalf("pgx cannot parse %q: %v", connStr, err)
	}
	if parsed.TLSConfig == nil || parsed.TLSConfig.InsecureSkipVerify || parsed.TLSConfig.ServerName != "db.example.com" {
		t.Errorf("verify-full must verify the certificate for the host, got %+v", parsed.TLSConfig)
	}
	if parsed.ConnectTimeout != 7*time.Second {
		t.Errorf("connect_timeout = %v", parsed.ConnectTimeout)
	}
	if parsed.RuntimeParams["application_name"] != "my app" {
		t.Errorf("application_name = %q", parsed.RuntimeParams["application_name"])
	}
}

func TestConnectionStringQuotesSpecialCharacters(t *testing.T) {
	for _, password := range []string{"pa ss", "it's", `back\slash`, "a=b", "", "tab\there", "p@ss:/?#"} {
		config := ConnectorConfig{Host: "localhost", Port: 5432, Database: "d", User: "u", Password: password}
		parsed, err := pgconn.ParseConfig(config.ConnectionString())
		if err != nil {
			t.Fatalf("password %q: %v", password, err)
		}
		if parsed.Password != password {
			t.Errorf("password %q came back as %q", password, parsed.Password)
		}
	}
}

func TestParseConnectionStringSSLMode(t *testing.T) {
	config, err := ParseConnectionString("postgresql://u:p@host:5433/db?sslmode=require&sslrootcert=/ca.pem&sslcert=/client.crt&sslkey=/client.key&connect_timeout=5")
	if err != nil {
		t.Fatal(err)
	}
	if config.SSLMode != "require" {
		t.Errorf("SSLMode = %q", config.SSLMode)
	}
	if config.Params != "connect_timeout=5&sslcert=%2Fclient.crt&sslkey=%2Fclient.key&sslrootcert=%2Fca.pem" {
		t.Errorf("Params = %q", config.Params)
	}
	if strings.Contains(config.Params, "sslmode") {
		t.Error("sslmode must not be repeated in Params")
	}

	plain, err := ParseConnectionString("postgresql://u:p@host/db")
	if err != nil {
		t.Fatal(err)
	}
	if plain.SSLMode != "" || plain.Params != "" {
		t.Errorf("no query: want empty SSLMode and Params, got %q %q", plain.SSLMode, plain.Params)
	}
}

func TestParseConnectionStringRejectsInvalidSSLMode(t *testing.T) {
	_, err := ParseConnectionString("postgresql://u:p@host/db?sslmode=yes")
	if err == nil || !strings.Contains(err.Error(), "invalid sslmode") {
		t.Fatalf("want invalid sslmode error, got %v", err)
	}
}

func TestParseConnectionStringRoundTripKeepsSSLMode(t *testing.T) {
	for _, mode := range []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"} {
		config, err := ParseConnectionString("postgresql://u:p@h/d?sslmode=" + mode)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		assertContains(t, config.ConnectionString(), "sslmode="+mode)
	}
}

func TestNewConnectorNotConnected(t *testing.T) {
	connector := NewConnector(DefaultConfig())

	if connector.IsConnected() {
		t.Error("New connector should not be connected")
	}
	if connector.Pool() != nil {
		t.Error("Pool should be nil before Connect()")
	}
}

func TestBindArgsParentIDs(t *testing.T) {
	ids := []interface{}{"uuid-1", "uuid-2", "uuid-3"}

	args, err := bindArgs([]SQLParam{{Kind: ParamParentIDs}}, ids)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if len(args) != 1 {
		t.Fatalf("Expected 1 arg, got %d", len(args))
	}
	bound, ok := args[0].([]interface{})
	if !ok || len(bound) != 3 || bound[0] != "uuid-1" || bound[2] != "uuid-3" {
		t.Fatalf("Unexpected bound ids: %#v", args[0])
	}
}

func TestBindArgsEmptyParentIDs(t *testing.T) {
	args, err := bindArgs([]SQLParam{{Kind: ParamParentIDs}}, []interface{}{})
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	bound, ok := args[0].([]interface{})
	if !ok || len(bound) != 0 {
		t.Fatalf("Expected empty id list, got %#v", args[0])
	}
}

func TestBindArgsValues(t *testing.T) {
	params := []SQLParam{
		{Kind: ParamString, Value: "x"},
		{Kind: ParamInt, Value: int64(7)},
		{Kind: ParamFloat, Value: 1.5},
		{Kind: ParamBool, Value: true},
		{Kind: ParamNull},
	}

	args, err := bindArgs(params, nil)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	want := []interface{}{"x", int64(7), 1.5, true, nil}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("arg %d: got %#v, want %#v", i, args[i], want[i])
		}
	}
}

func TestBindArgsRejectsInvalidParams(t *testing.T) {
	if _, err := bindArgs([]SQLParam{{Kind: ParamParentIDs}}, nil); err == nil {
		t.Error("Expected error for parent ids without a parent query")
	}
	if _, err := bindArgs([]SQLParam{{Kind: "Other"}}, nil); err == nil {
		t.Error("Expected error for unknown parameter kind")
	}
}

func TestExtractIDs(t *testing.T) {
	rows := []Row{
		{"id": "uuid-1", "name": "User 1"},
		{"id": "uuid-2", "name": "User 2"},
		{"id": "uuid-3", "name": "User 3"},
	}

	ids := extractIDs(rows, "id")

	if len(ids) != 3 {
		t.Fatalf("Expected 3 IDs, got %d", len(ids))
	}
	if ids[0] != "uuid-1" {
		t.Errorf("Expected uuid-1, got %v", ids[0])
	}
}

func TestExtractIDsMissingField(t *testing.T) {
	rows := []Row{
		{"name": "User 1"},
		{"name": "User 2"},
	}

	ids := extractIDs(rows, "id")

	if len(ids) != 0 {
		t.Errorf("Expected 0 IDs for missing field, got %d", len(ids))
	}
}

func TestInferEntityNameFromRelation(t *testing.T) {
	if got := inferEntityNameFromRelation("posts"); got != "Post" {
		t.Errorf("Expected Post, got %s", got)
	}

	if got := inferEntityNameFromRelation("orders.items"); got != "Item" {
		t.Errorf("Expected Item, got %s", got)
	}
}

func TestRelationParentPath(t *testing.T) {
	parent, ok := relationParentPath("orders.items")
	if !ok {
		t.Fatal("Expected nested relation to have parent path")
	}
	if parent != "orders" {
		t.Errorf("Expected parent orders, got %s", parent)
	}

	_, ok = relationParentPath("orders")
	if ok {
		t.Error("Expected top-level relation to have no parent path")
	}
}

func TestRowHelpers(t *testing.T) {
	row := Row{
		"name":  "Ana",
		"age":   int64(25),
		"email": "ana@mail.com",
	}

	if row.String("name") != "Ana" {
		t.Errorf("Expected Ana, got %s", row.String("name"))
	}
	if row.Int("age") != 25 {
		t.Errorf("Expected 25, got %d", row.Int("age"))
	}
	if row.String("missing") != "" {
		t.Errorf("Expected empty string for missing field")
	}
	if row.Int("missing") != 0 {
		t.Errorf("Expected 0 for missing field")
	}
}

func TestQueryResultHelpers(t *testing.T) {
	result := &QueryResult{
		Entity: "User",
		Rows: []Row{
			{"id": "1", "name": "Ana"},
			{"id": "2", "name": "Bob"},
		},
		Relations: map[string][]Row{},
	}

	if result.Count() != 2 {
		t.Errorf("Expected count 2, got %d", result.Count())
	}
	if result.IsEmpty() {
		t.Error("Expected non-empty result")
	}

	empty := &QueryResult{Entity: "User", Rows: []Row{}}
	if !empty.IsEmpty() {
		t.Error("Expected empty result")
	}
}

func TestEngineNotConnected(t *testing.T) {
	eng := NewEngineWithoutSchema()

	if eng.IsConnected() {
		t.Error("New engine should not be connected")
	}
}
