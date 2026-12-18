package engine

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
	"github.com/jackc/pgx/v5"
)

// Executor runs queries against PostgreSQL
type Executor struct {
	connector *Connector
}

// NewExecutor creates an executor from a connector
func NewExecutor(connector *Connector) *Executor {
	return &Executor{connector: connector}
}

// Execute runs a generated query against the database.
func (ex *Executor) Execute(ctx context.Context, qb *QueryBuilder, generated *GeneratedSQL) (*QueryResult, error) {
	if qb == nil || qb.engine == nil {
		return nil, fmt.Errorf("query builder has no engine")
	}
	if err := qb.engine.schema.CheckRuntimeNaming(); err != nil {
		return nil, err
	}
	if ex.connector == nil || !ex.connector.IsConnected() {
		return nil, fmt.Errorf("not connected to database")
	}

	debugCtx := qb.getDebugContext()

	// Create identity map for this query.
	identityMap := NewIdentityMapForSchema(qb.engine.schema)
	root, err := identityMap.schema.RuntimeEntity(qb.query.Entity)
	if err != nil {
		return nil, err
	}

	// Execute main query
	mainArgs, err := bindArgs(generated.MainParams, nil)
	if err != nil {
		return nil, fmt.Errorf("main query failed: %w", err)
	}
	mainRows, err := ex.executeQuery(ctx, generated.executionSQL(), mainArgs...)
	if err != nil {
		return nil, fmt.Errorf("main query failed: %w", err)
	}

	for i, row := range mainRows {
		mainRows[i] = root.LogicalRow(row)
	}
	// A projection must not replace a full row reached by a self-reference.
	if len(qb.query.SelectFields) == 0 {
		mainRows = identityMap.Deduplicate(qb.query.Entity, mainRows)
	}
	relations := make(map[string][]Row)
	for i, eager := range generated.EagerQueries {
		if len(eager) != 2 || i >= len(generated.EagerBatches) {
			return nil, fmt.Errorf("invalid eager query format")
		}
		path := eager[0]
		batch := generated.EagerBatches[i]
		meta, err := identityMap.schema.RuntimeEntity(batch.Target)
		if err != nil {
			return nil, err
		}
		parents := mainRows
		if parent, ok := relationParentPath(path); ok {
			parents = relations[parent]
		}
		start := time.Now()
		plans, err := batch.bind(parents, maxBindParams)
		if err != nil {
			return nil, fmt.Errorf("include %s: %w", path, err)
		}
		var rows []Row
		for _, plan := range plans {
			debugCtx.LogEagerSQL(path, plan.sql, nil)
			part, err := ex.executeQuery(ctx, plan.sql, plan.args...)
			if err != nil {
				return nil, fmt.Errorf("eager query '%s' failed: %w", path, err)
			}
			for _, row := range part {
				rows = append(rows, meta.LogicalRow(row))
			}
		}
		rows = identityMap.Deduplicate(batch.Target, rows)
		debugCtx.LogEagerTrace(path, time.Since(start), len(rows))
		relations[path] = rows
		if leaf := relationLeafName(path); leaf != path {
			if _, exists := relations[leaf]; !exists {
				relations[leaf] = rows
			}
		}
	}
	if len(qb.query.SelectFields) > 0 && len(generated.EagerBatches) > 0 {
		for _, row := range mainRows {
			for name := range row {
				if !slices.Contains(qb.query.SelectFields, name) {
					delete(row, name)
				}
			}
		}
	}

	return &QueryResult{
		Entity:    qb.query.Entity,
		Rows:      mainRows,
		Relations: relations,
	}, nil
}

// PostgreSQL extended query protocol uses a 16-bit parameter count.
const maxBindParams = 65535

type boundBatch struct {
	sql  string
	args []any
}

// bind builds an IN list of complete relation tuples. Values are separate
// pgx arguments. NULL foreign keys do not participate in equality joins.
func (batch EagerBatch) bind(rows []Row, limit int) ([]boundBatch, error) {
	if len(batch.Fields) == 0 || len(batch.Fields) > limit || batch.Prefix == "" {
		return nil, fmt.Errorf("invalid batch plan")
	}
	var sql strings.Builder
	sql.WriteString(batch.Prefix)
	var args []any
	var plans []boundBatch
	flush := func() {
		sql.WriteByte(')')
		plans = append(plans, boundBatch{sql.String(), args})
		sql.Reset()
		sql.WriteString(batch.Prefix)
		args = nil
	}
	seen := map[string]bool{}
	for _, row := range rows {
		tuple := KeyTuple{Fields: batch.Fields}
		for _, field := range batch.Fields {
			value, ok := row[field]
			if !ok {
				return nil, fmt.Errorf("missing relation field %s", field)
			}
			if value == nil {
				break
			}
			tuple.Values = append(tuple.Values, value)
		}
		if len(tuple.Values) != len(batch.Fields) {
			continue
		}
		if key := tuple.String(); key != "" {
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		if len(args)+len(tuple.Values) > limit {
			flush()
		}
		if len(args) > 0 {
			sql.WriteByte(',')
		}
		sql.WriteByte('(')
		for i, value := range tuple.Values {
			if i > 0 {
				sql.WriteByte(',')
			}
			args = append(args, value)
			sql.WriteByte('$')
			sql.WriteString(strconv.Itoa(len(args)))
		}
		sql.WriteByte(')')
	}
	if len(args) > 0 {
		flush()
	}
	return plans, nil
}

func (g *GeneratedSQL) executionSQL() string {
	if g.ExecutionQuery != "" {
		return g.ExecutionQuery
	}
	return g.MainQuery
}

// Only for schema-free callers. Execution uses the declared target.
func inferEntityNameFromRelation(path string) string {
	name, _ := ffi.TableToEntity(relationLeafName(path))
	return name
}

func relationParentPath(relName string) (string, bool) {
	idx := strings.LastIndex(relName, ".")
	if idx <= 0 {
		return "", false
	}
	return relName[:idx], true
}

func relationLeafName(relName string) string {
	idx := strings.LastIndex(relName, ".")
	if idx == -1 {
		return relName
	}
	return relName[idx+1:]
}

// bindArgs converts generated parameters into pgx arguments. parentIDs
// supplies the value of a ParentIds parameter.
func bindArgs(params []SQLParam, parentIDs []interface{}) ([]interface{}, error) {
	args := make([]interface{}, len(params))
	for i, param := range params {
		switch param.Kind {
		case ParamParentIDs:
			if parentIDs == nil {
				return nil, fmt.Errorf("parameter $%d needs parent ids", i+1)
			}
			args[i] = parentIDs
		case ParamNull:
			args[i] = nil
		case ParamString, ParamInt, ParamFloat, ParamBool:
			args[i] = param.Value
		default:
			return nil, fmt.Errorf("unsupported parameter kind %q", param.Kind)
		}
	}
	return args, nil
}

// executeQuery runs a single SQL query with bind arguments and returns rows.
func (ex *Executor) executeQuery(ctx context.Context, sql string, args ...interface{}) ([]Row, error) {
	rows, err := ex.connector.Pool().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRows(rows)
}

// scanRows converts pgx rows into Row.
func scanRows(rows pgx.Rows) ([]Row, error) {
	var result []Row
	columns := rows.FieldDescriptions()

	for rows.Next() {
		values, err := RowValues(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan row: %w", err)
		}

		row := make(Row)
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

// extractIDs pulls a field from all rows and converts UUID values to string.
func extractIDs(rows []Row, field string) []interface{} {
	ids := make([]interface{}, 0, len(rows))
	for _, row := range rows {
		if id, ok := row[field]; ok {
			switch v := id.(type) {
			case []byte:
				ids = append(ids, string(v))
			case [16]byte:
				ids = append(ids, uuidToString(v))
			case string:
				ids = append(ids, v)
			default:
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// uuidToString converts a [16]byte UUID to standard format.
func uuidToString(uuid [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x",
		uuid[0:4],
		uuid[4:6],
		uuid[6:8],
		uuid[8:10],
		uuid[10:16])
}
