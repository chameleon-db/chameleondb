package mutation

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
)

// INSERT BUILDER

type InsertBuilder struct {
	schema    *engine.Schema
	connector *engine.Connector
	entity    string
	values    map[string]interface{}
	config    engine.ValidatorConfig

	// debugLevel controls mutation debug verbosity.
	debugLevel *engine.DebugLevel
	debug      *engine.DebugContext
}

func NewInsertBuilder(schema *engine.Schema, connector *engine.Connector, entity string) *InsertBuilder {
	return &InsertBuilder{
		schema:    schema,
		connector: connector,
		entity:    entity,
		values:    make(map[string]interface{}),
		config:    engine.DefaultValidatorConfig(),
	}
}

// Set implements engine.InsertMutation
func (ib *InsertBuilder) Set(field string, value interface{}) engine.InsertMutation {
	ib.values[field] = value
	return ib
}

// Debug implements engine.InsertMutation
func (ib *InsertBuilder) Debug() engine.InsertMutation {
	level := engine.DebugSQL
	ib.debugLevel = &level
	return ib
}

// Execute implements engine.InsertMutation
func (ib *InsertBuilder) Execute(ctx context.Context) (*engine.InsertResult, error) {
	meta, err := ib.schema.RuntimeEntity(ib.entity)
	if err != nil {
		return nil, err
	}
	start := time.Now()

	// Validate
	validator := engine.NewValidator(ib.schema, ib.config)
	if err := validator.ValidateInsertInput(ib.entity, ib.values); err != nil {
		return nil, err
	}

	// Generate SQL
	sql, orderedValues, err := ib.generateSQL()
	if err != nil {
		return nil, err
	}

	if ib.shouldDebug() {
		debug := ib.debugContext()
		debug.LogMutationSQL("INSERT", ib.entity, sql)
		debug.LogNamedParams(sortedKeys(ib.values), orderedValues)
	}

	// Execute via pgx
	rows, err := ib.connector.Pool().Query(ctx, sql, orderedValues...)
	if err != nil {
		return nil, mapDatabaseError(err, ib.entity, "INSERT", ib.values)
	}
	defer rows.Close()

	// Parse RETURNING *.
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, mapDatabaseError(err, ib.entity, "INSERT", ib.values)
		}
		return nil, fmt.Errorf("INSERT executed but returned no rows (check required fields)")
	}

	values, err := engine.RowValues(rows)
	if err != nil {
		return nil, fmt.Errorf("failed to scan result: %w", err)
	}

	record := make(map[string]interface{})
	columns := rows.FieldDescriptions()
	for i, col := range columns {
		record[col.Name] = values[i]
	}

	record = meta.LogicalRow(record)
	result := &engine.InsertResult{
		ID:       meta.RowKey(record),
		Record:   record,
		Affected: 1,
	}

	duration := time.Since(start)

	if ib.shouldTrace() {
		ib.debugContext().LogMutationTrace("INSERT", ib.entity, duration, 1)
	}

	return result, nil
}

func (ib *InsertBuilder) shouldDebug() bool {
	return ib.debugContext().Level >= engine.DebugSQL
}

func (ib *InsertBuilder) shouldTrace() bool {
	return ib.debugContext().Level >= engine.DebugTrace
}

func (ib *InsertBuilder) SetDebugContext(debug *engine.DebugContext) {
	ib.debug = debug
}

func (ib *InsertBuilder) debugContext() *engine.DebugContext {
	return effectiveDebugContext(ib.debug, ib.debugLevel)
}

func (ib *InsertBuilder) generateSQL() (string, []interface{}, error) {
	quotedTable, meta, err := mutationTable(ib.schema, ib.entity, ib.values, nil)
	if err != nil {
		return "", nil, err
	}

	var fields []string
	var placeholders []string
	var values []interface{}

	// Get field names and sort them for consistent order
	for field := range ib.values {
		fields = append(fields, field)
	}
	sort.Strings(fields)

	// Build placeholders and values in sorted order
	columns := make([]string, 0, len(fields))
	for i, field := range fields {
		column, err := meta.QuoteColumn(field)
		if err != nil {
			return "", nil, fmt.Errorf("invalid field name %q", field)
		}
		value, err := encodeFieldValue(ib.schema, ib.entity, field, ib.values[field])
		if err != nil {
			return "", nil, err
		}
		columns = append(columns, column)
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		values = append(values, value)
	}

	sql := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s) RETURNING *",
		quotedTable,
		strings.Join(columns, ", "),
		strings.Join(placeholders, ", "),
	)

	return sql, values, nil
}

// UPDATE BUILDER

type UpdateBuilder struct {
	keyErr    error
	schema    *engine.Schema
	connector *engine.Connector
	entity    string
	filters   map[string]interface{}
	updates   map[string]interface{}
	config    engine.ValidatorConfig

	// debugLevel controls mutation debug verbosity.
	debugLevel *engine.DebugLevel
	debug      *engine.DebugContext
	forceAll   bool
}

func NewUpdateBuilder(schema *engine.Schema, connector *engine.Connector, entity string, key ...any) *UpdateBuilder {
	builder := &UpdateBuilder{
		schema:    schema,
		connector: connector,
		entity:    entity,
		filters:   make(map[string]interface{}),
		updates:   make(map[string]interface{}),
		config:    engine.DefaultValidatorConfig(),
	}
	tuple, err := schema.MutationKey(entity, key...)
	builder.keyErr = err
	for i, field := range tuple.Fields {
		builder.Filter(field, "eq", tuple.Values[i])
	}
	return builder
}

// Filter implements engine.UpdateMutation
func (ub *UpdateBuilder) Filter(field string, op string, value interface{}) engine.UpdateMutation {
	key := fmt.Sprintf("%s:%s", field, strings.ToLower(op))
	if _, exists := ub.filters[key]; exists {
		ub.keyErr = fmt.Errorf("duplicate filter %s", field)
	}
	ub.filters[key] = value
	return ub
}

// Set implements engine.UpdateMutation
func (ub *UpdateBuilder) Set(field string, value interface{}) engine.UpdateMutation {
	ub.updates[field] = value
	return ub
}

// Debug implements engine.UpdateMutation
func (ub *UpdateBuilder) Debug() engine.UpdateMutation {
	level := engine.DebugSQL
	ub.debugLevel = &level
	return ub
}

// Execute implements engine.UpdateMutation
func (ub *UpdateBuilder) Execute(ctx context.Context) (*engine.UpdateResult, error) {
	if ub.keyErr != nil {
		return nil, ub.keyErr
	}
	meta, err := ub.schema.RuntimeEntity(ub.entity)
	if err != nil {
		return nil, err
	}
	start := time.Now()

	// Validate
	validator := engine.NewValidator(ub.schema, ub.config)
	if err := validator.ValidateUpdateInput(
		ub.entity,
		ub.parseFilters(),
		ub.updates,
	); err != nil {
		return nil, err
	}

	// Generate SQL
	sql, orderedValues, err := ub.generateSQL()
	if err != nil {
		return nil, err
	}

	if ub.shouldDebug() {
		debug := ub.debugContext()
		debug.LogMutationSQL("UPDATE", ub.entity, sql)
		labels := append(sortedKeys(ub.updates), filterLabels(ub.filters)...)
		debug.LogNamedParams(labels, orderedValues)
	}

	// Execute via pgx
	rows, err := ub.connector.Pool().Query(ctx, sql, orderedValues...)
	if err != nil {
		return nil, mapDatabaseError(err, ub.entity, "UPDATE", ub.updates)
	}
	defer rows.Close()

	// Parse RETURNING * (all updated rows)
	var records []map[string]interface{}
	columns := rows.FieldDescriptions()

	for rows.Next() {
		values, err := engine.RowValues(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan result: %w", err)
		}

		record := make(map[string]interface{})
		for i, col := range columns {
			record[col.Name] = values[i]
		}
		records = append(records, meta.LogicalRow(record))
	}

	if err := rows.Err(); err != nil {
		return nil, mapDatabaseError(err, ub.entity, "UPDATE", ub.updates)
	}

	duration := time.Since(start)

	if ub.shouldTrace() {
		ub.debugContext().LogMutationTrace("UPDATE", ub.entity, duration, len(records))
	}

	return &engine.UpdateResult{
		Records:  records,
		Affected: len(records),
	}, nil
}

func (ub *UpdateBuilder) shouldDebug() bool {
	return ub.debugContext().Level >= engine.DebugSQL
}

func (ub *UpdateBuilder) shouldTrace() bool {
	return ub.debugContext().Level >= engine.DebugTrace
}

func (ub *UpdateBuilder) SetDebugContext(debug *engine.DebugContext) {
	ub.debug = debug
}

func (ub *UpdateBuilder) debugContext() *engine.DebugContext {
	return effectiveDebugContext(ub.debug, ub.debugLevel)
}

func (ub *UpdateBuilder) generateSQL() (string, []interface{}, error) {
	if ub.keyErr != nil {
		return "", nil, ub.keyErr
	}
	tableName, meta, err := mutationTable(ub.schema, ub.entity, ub.updates, ub.filters)
	if err != nil {
		return "", nil, err
	}

	var setClauses []string
	var values []interface{}
	paramIndex := 1

	// SET clauses - sort fields for consistent order
	var updateFields []string
	for field := range ub.updates {
		updateFields = append(updateFields, field)
	}
	sort.Strings(updateFields)

	for _, field := range updateFields {
		column, err := meta.QuoteColumn(field)
		if err != nil {
			return "", nil, fmt.Errorf("invalid field name %q", field)
		}
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", column, paramIndex))
		value, err := encodeFieldValue(ub.schema, ub.entity, field, ub.updates[field])
		if err != nil {
			return "", nil, err
		}
		values = append(values, value)
		paramIndex++
	}

	if len(setClauses) == 0 {
		return "", nil, fmt.Errorf("UPDATE requires at least one field to set")
	}

	// WHERE clauses (sorted by buildWhere for consistent order)
	whereClauses, whereValues, err := renderWhere(ub.filters, paramIndex, meta.QuoteColumn)
	if err != nil {
		return "", nil, err
	}

	if len(whereClauses) == 0 {
		return "", nil, fmt.Errorf("UPDATE without filters is blocked")
	}

	values = append(values, whereValues...)

	sql := fmt.Sprintf(
		"UPDATE %s SET %s WHERE %s RETURNING *",
		tableName,
		strings.Join(setClauses, ", "),
		strings.Join(whereClauses, " AND "),
	)

	return sql, values, nil
}

func (ub *UpdateBuilder) parseFilters() map[string]interface{} {
	result := make(map[string]interface{})
	for key, value := range ub.filters {
		parts := strings.SplitN(key, ":", 2)
		if len(parts) > 0 {
			result[parts[0]] = value
		}
	}
	return result
}

// DELETE BUILDER

type DeleteBuilder struct {
	keyErr         error
	schema         *engine.Schema
	connector      *engine.Connector
	entity         string
	filters        map[string]interface{}
	config         engine.ValidatorConfig
	forceDeleteAll bool

	// debugLevel controls mutation debug verbosity.
	debugLevel *engine.DebugLevel
	debug      *engine.DebugContext
}

func NewDeleteBuilder(schema *engine.Schema, connector *engine.Connector, entity string, key ...any) *DeleteBuilder {
	builder := &DeleteBuilder{
		schema:    schema,
		connector: connector,
		entity:    entity,
		filters:   make(map[string]interface{}),
		config:    engine.DefaultValidatorConfig(),
	}
	tuple, err := schema.MutationKey(entity, key...)
	builder.keyErr = err
	for i, field := range tuple.Fields {
		builder.Filter(field, "eq", tuple.Values[i])
	}
	return builder
}

// Filter implements engine.DeleteMutation
func (db *DeleteBuilder) Filter(field string, op string, value interface{}) engine.DeleteMutation {
	key := fmt.Sprintf("%s:%s", field, strings.ToLower(op))
	if _, exists := db.filters[key]; exists {
		db.keyErr = fmt.Errorf("duplicate filter %s", field)
	}
	db.filters[key] = value
	return db
}

// Debug implements engine.DeleteMutation
func (db *DeleteBuilder) Debug() engine.DeleteMutation {
	level := engine.DebugSQL
	db.debugLevel = &level
	return db
}

// Execute implements engine.DeleteMutation
func (db *DeleteBuilder) Execute(ctx context.Context) (*engine.DeleteResult, error) {
	if db.keyErr != nil {
		return nil, db.keyErr
	}
	if err := db.schema.CheckRuntimeNaming(); err != nil {
		return nil, err
	}
	start := time.Now()

	// Validate
	validator := engine.NewValidator(db.schema, db.config)
	if err := validator.ValidateDeleteInput(
		db.entity,
		db.parseFilters(),
		db.forceDeleteAll,
	); err != nil {
		return nil, err
	}

	// Generate SQL
	sql, orderedValues, err := db.generateSQL()
	if err != nil {
		return nil, err
	}

	if db.shouldDebug() {
		debug := db.debugContext()
		debug.LogMutationSQL("DELETE", db.entity, sql)
		debug.LogNamedParams(filterLabels(db.filters), orderedValues)
	}

	// Execute via pgx
	commandTag, err := db.connector.Pool().Exec(ctx, sql, orderedValues...)
	if err != nil {
		return nil, mapDatabaseError(err, db.entity, "DELETE", nil)
	}

	affected := int(commandTag.RowsAffected())

	duration := time.Since(start)

	if db.shouldTrace() {
		db.debugContext().LogMutationTrace("DELETE", db.entity, duration, affected)
	}

	return &engine.DeleteResult{
		Affected: affected,
	}, nil
}

func (db *DeleteBuilder) shouldDebug() bool {
	return db.debugContext().Level >= engine.DebugSQL
}

func (db *DeleteBuilder) shouldTrace() bool {
	return db.debugContext().Level >= engine.DebugTrace
}

func (db *DeleteBuilder) SetDebugContext(debug *engine.DebugContext) {
	db.debug = debug
}

func (db *DeleteBuilder) debugContext() *engine.DebugContext {
	return effectiveDebugContext(db.debug, db.debugLevel)
}

func (db *DeleteBuilder) generateSQL() (string, []interface{}, error) {
	if db.keyErr != nil {
		return "", nil, db.keyErr
	}
	tableName, meta, err := mutationTable(db.schema, db.entity, nil, db.filters)
	if err != nil {
		return "", nil, err
	}

	whereClauses, values, err := renderWhere(db.filters, 1, meta.QuoteColumn)
	if err != nil {
		return "", nil, err
	}

	if len(whereClauses) == 0 {
		return "", nil, fmt.Errorf("DELETE without filters is blocked")
	}

	sql := fmt.Sprintf(
		"DELETE FROM %s WHERE %s",
		tableName,
		strings.Join(whereClauses, " AND "),
	)

	return sql, values, nil
}

func (db *DeleteBuilder) parseFilters() map[string]interface{} {
	result := make(map[string]interface{})
	for key, value := range db.filters {
		parts := strings.Split(key, ":")
		if len(parts) > 0 {
			result[parts[0]] = value
		}
	}
	return result
}

// UTILITIES

// encodeFieldValue converts a value written to a field into the driver
// argument (engine.EncodeFieldValue: json and [json] encoding). Unknown
// entities and fields pass the value through; validation reports them.
func encodeFieldValue(schema *engine.Schema, entity, field string, value interface{}) (interface{}, error) {
	if schema == nil {
		return value, nil
	}
	ent := schema.GetEntity(entity)
	if ent == nil {
		return value, nil
	}
	return engine.EncodeFieldValue(ent.Fields[field], value)
}

// Resolve logical names before quoting. A valid PostgreSQL identifier is
// not necessarily an entity or field in the loaded schema.
func mutationTable(schema *engine.Schema, entity string, writes, filters map[string]interface{}) (string, *engine.RuntimeEntity, error) {
	if err := schema.CheckRuntimeNaming(); err != nil {
		return "", nil, err
	}
	ent := schema.GetEntity(entity)
	if ent == nil {
		return "", nil, fmt.Errorf("unknown entity %q", entity)
	}
	for _, field := range sortedKeys(writes) {
		if ent.Fields[field] == nil {
			return "", nil, fmt.Errorf("unknown field %q in %q", field, entity)
		}
	}
	for _, key := range sortedKeys(filters) {
		field, _, _ := strings.Cut(key, ":")
		if ent.Fields[field] == nil {
			return "", nil, fmt.Errorf("unknown filter field %q in %q", field, entity)
		}
	}
	meta, err := schema.RuntimeEntity(entity)
	if err != nil {
		return "", nil, err
	}
	if err := meta.CheckKeyFilters(filters); err != nil {
		return "", nil, err
	}
	table, err := engine.QuoteIdent(meta.Table)
	return table, meta, err
}

// quotedTableName handles declared entity names under the default strategy.
func quotedTableName(entity string) (string, error) {
	if entity == "" {
		return "", fmt.Errorf("empty entity name")
	}
	table, err := ffi.EntityToTable(entity)
	if err != nil {
		return "", fmt.Errorf("invalid table name for entity %q: %w", entity, err)
	}
	quoted, err := engine.QuoteIdent(table)
	if err != nil {
		return "", fmt.Errorf("invalid table name for entity %q", entity)
	}
	return quoted, nil
}

func mutationOperatorToSQL(op string) (string, error) {
	switch strings.ToLower(op) {
	case "eq":
		return "=", nil
	case "neq", "ne":
		return "!=", nil
	case "gt":
		return ">", nil
	case "gte":
		return ">=", nil
	case "lt":
		return "<", nil
	case "lte":
		return "<=", nil
	case "like":
		return "LIKE", nil
	case "ilike":
		return "ILIKE", nil
	default:
		return "", fmt.Errorf("unsupported filter operator: %s", op)
	}
}
