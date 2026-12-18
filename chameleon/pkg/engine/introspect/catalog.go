package introspect

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Catalog is the observed part of chm2. Logical names exist only in declarations.
type Catalog struct {
	Format      string        `json:"format"`
	Storage     Storage       `json:"storage"`
	Unsupported []Unsupported `json:"unsupported"`
}

type Storage struct {
	Tables []StoredTable `json:"tables"`
}

type StoredTable struct {
	Name        string           `json:"name"`
	Columns     []StoredColumn   `json:"columns"`
	PrimaryKey  []string         `json:"primary_key"`
	Unique      [][]string       `json:"unique"`
	ForeignKeys []ForeignKeyInfo `json:"foreign_keys"`
}

type StoredColumn struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Nullable bool     `json:"nullable"`
	Default  *Default `json:"default"`
}

func canonicalType(sql string) string {
	if inner, ok := strings.CutSuffix(sql, "[]"); ok {
		if base := canonicalType(inner); base != "" {
			return "array<" + base + ">"
		}
		return ""
	}
	switch sql {
	case "integer":
		return "int32"
	case "smallint":
		return "int16"
	case "timestamp without time zone":
		return "local_datetime"
	case "time without time zone":
		return "time"
	case "bytea":
		return "bytes"
	case "character", "real", "json":
		return ""
	}
	m := mapColumn(sql)
	if !m.mapped || m.warning != "" {
		return ""
	}
	switch m.dslType {
	case "timestamp":
		return "instant"
	case "int":
		return "int64"
	case "float":
		return "float64"
	}
	return m.dslType
}

// Project sorts columns by physical name without changing their ordinal order
// in the reader or the order of columns inside a key.
func Project(tables []TableInfo) (Catalog, error) {
	doc := Catalog{Format: "chm2", Storage: Storage{Tables: []StoredTable{}}, Unsupported: []Unsupported{}}
	for _, t := range tables {
		table := StoredTable{Name: t.Name, PrimaryKey: t.PrimaryKey, Unique: t.Unique, ForeignKeys: t.ForeignKeys, Columns: []StoredColumn{}}

		for _, c := range t.Columns {
			typ := canonicalType(c.Type)
			def := observedDefault(c, mapColumn(c.Type).dslType)
			if typ == "" {
				return Catalog{}, fmt.Errorf("no canonical type for %q.%q (%s)", t.Name, c.Name, c.Type)
			}
			if c.Generated || c.DefaultVal != nil && def == nil {
				return Catalog{}, fmt.Errorf("no canonical default for %q.%q", t.Name, c.Name)
			}
			table.Columns = append(table.Columns, StoredColumn{c.Name, typ, c.Nullable, def})
		}
		slices.SortFunc(table.Columns, func(a, b StoredColumn) int { return cmp.Compare(a.Name, b.Name) })
		doc.Storage.Tables = append(doc.Storage.Tables, table)
	}
	slices.SortFunc(doc.Storage.Tables, func(a, b StoredTable) int { return cmp.Compare(a.Name, b.Name) })
	doc.Unsupported = Findings(tables)
	return doc, nil
}

// Findings lists unsupported constraints and indexes in stable path order.
func Findings(tables []TableInfo) []Unsupported {
	items := []Unsupported{}
	for _, t := range tables {
		items = append(items, t.Unsupported...)
	}
	slices.SortFunc(items, func(a, b Unsupported) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Construct, b.Construct))
	})
	return items
}
