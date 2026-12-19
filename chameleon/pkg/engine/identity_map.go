package engine

type IdentityMap struct {
	schema  *Schema
	objects map[string]map[string]Row
}

// NewIdentityMapForSchema resolves every identity from the schema.
func NewIdentityMapForSchema(schema *Schema) *IdentityMap {
	m := NewIdentityMap()
	m.schema = schema
	return m
}

// NewIdentityMap retains the single-field default for schema-free callers.
func NewIdentityMap() *IdentityMap {
	return &IdentityMap{
		objects: make(map[string]map[string]Row),
	}
}

// Deduplicate processes rows and returns a deduplicated slice.
func (im *IdentityMap) Deduplicate(entity string, rows []Row) []Row {
	if len(rows) == 0 {
		return rows
	}

	if im.objects[entity] == nil {
		im.objects[entity] = make(map[string]Row)
	}

	fields := im.primaryKey(entity)
	if len(fields) == 0 {
		return rows
	}
	result := make([]Row, 0, len(rows))

	for _, row := range rows {
		tuple := KeyTuple{Fields: fields}
		for _, field := range fields {
			if row[field] == nil {
				break
			}
			tuple.Values = append(tuple.Values, row[field])
		}
		id := tuple.String()
		if id == "" {
			result = append(result, row)
			continue
		}

		if existing, ok := im.objects[entity][id]; ok {
			result = append(result, existing)
		} else {
			im.objects[entity][id] = row
			result = append(result, row)
		}
	}

	return result
}

// primaryKey keeps the legacy constructor usable for callers without a schema.
// The executor always supplies its schema, including for keyless tables.
func (im *IdentityMap) primaryKey(entity string) []string {
	if im.schema == nil {
		return []string{legacyPrimaryKey()}
	}
	meta, err := im.schema.RuntimeEntity(entity)
	if err != nil {
		return nil
	}
	return meta.keys
}
