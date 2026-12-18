package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/chameleon-db/chameleondb/chameleon/internal/ffi"
)

// Key identifies a row by the logical names of its primary fields.
type Key map[string]any

// KeyTuple preserves declaration order regardless of map iteration.
type KeyTuple struct {
	Fields []string
	Values []any
}

func (k KeyTuple) String() string {
	if len(k.Fields) != len(k.Values) {
		return ""
	}
	var b strings.Builder
	for i, name := range k.Fields {
		v := k.Values[i]
		data, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		fmt.Fprintf(&b, "%d:%s%T:%d:%s", len(name), name, v, len(data), data)
	}
	return b.String()
}

// RuntimeEntity maps logical fields to physical names resolved by the core.
type RuntimeEntity struct {
	Table   string
	Columns map[string]string
	Primary []string
	fields  map[string]string
	keys    []string
}

func (s *Schema) runtimeEntities() (map[string]*RuntimeEntity, error) {
	if s == nil {
		return nil, fmt.Errorf("schema not loaded")
	}
	if s.runtime != nil || s.runtimeErr != nil {
		return s.runtime, s.runtimeErr
	}
	// Hand-built schemas can omit empty maps. Rust expects objects.
	input := Schema{Naming: s.Naming, Entities: make([]*Entity, 0, len(s.Entities))}
	for _, e := range s.Entities {
		if e == nil {
			return nil, fmt.Errorf("nil entity")
		}
		copy := *e
		if copy.Fields == nil {
			copy.Fields = map[string]*Field{}
		}
		copy.Relations = map[string]*Relation{}
		input.Entities = append(input.Entities, &copy)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	result, err := ffi.RuntimeSchema(string(raw))
	if err != nil {
		return nil, err
	}
	var entities map[string]*RuntimeEntity
	if err = json.Unmarshal([]byte(result), &entities); err != nil {
		return nil, err
	}
	for _, e := range input.Entities {
		m := entities[e.Name]
		if m == nil {
			return nil, fmt.Errorf("missing metadata for %s", e.Name)
		}
		m.fields = make(map[string]string, len(m.Columns))
		for _, name := range sortedFieldNames(e) {
			col := m.Columns[name]
			if _, ok := m.fields[col]; ok {
				return nil, fmt.Errorf("duplicate column %q in %s", col, e.Name)
			}
			m.fields[col] = name
		}
		for _, col := range m.Primary {
			field, ok := m.fields[col]
			if !ok {
				return nil, fmt.Errorf("unknown primary column %q in %s", col, e.Name)
			}
			m.keys = append(m.keys, field)
		}
	}
	return entities, nil
}

func (s *Schema) RuntimeEntity(name string) (*RuntimeEntity, error) {
	entities, err := s.runtimeEntities()
	if err != nil {
		return nil, err
	}
	m := entities[name]
	if m == nil {
		return nil, fmt.Errorf("unknown entity %q", name)
	}
	return m, nil
}

func (m *RuntimeEntity) QuoteColumn(field string) (string, error) {
	col, ok := m.Columns[field]
	if !ok {
		return "", fmt.Errorf("unknown field %q", field)
	}
	return QuoteIdent(col)
}

func (m *RuntimeEntity) LogicalRow(row Row) Row {
	out := make(Row, len(row))
	for col, v := range row {
		if name, ok := m.fields[col]; ok {
			out[name] = v
		}
	}
	return out
}

func (m *RuntimeEntity) RowKey(row Row) any {
	if len(m.keys) == 0 {
		return nil
	}
	if len(m.keys) == 1 {
		return row[m.keys[0]]
	}
	key := Key{}
	for _, name := range m.keys {
		key[name] = row[name]
	}
	return key
}

func (s *Schema) KeyTuple(entity string, input any) (KeyTuple, error) {
	m, err := s.RuntimeEntity(entity)
	if err != nil {
		return KeyTuple{}, err
	}
	if len(m.keys) == 0 {
		return KeyTuple{}, fmt.Errorf("%s has no primary key and cannot be addressed by identity", entity)
	}
	key, ok := input.(Key)
	if raw, isMap := input.(map[string]any); isMap {
		key, ok = Key(raw), true
	}
	if !ok && len(m.keys) == 1 {
		key = Key{m.keys[0]: input}
	}
	invalid := func() (KeyTuple, error) {
		return KeyTuple{}, fmt.Errorf("%s requires a complete primary key (%s)", entity, strings.Join(m.keys, ", "))
	}
	if len(key) != len(m.keys) {
		return invalid()
	}
	tuple := KeyTuple{Fields: append([]string(nil), m.keys...)}
	for _, name := range m.keys {
		v := key[name]
		if v == nil {
			return invalid()
		}
		switch reflect.ValueOf(v).Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
			if reflect.ValueOf(v).IsNil() {
				return invalid()
			}
		}
		tuple.Values = append(tuple.Values, v)
	}
	return tuple, nil
}
