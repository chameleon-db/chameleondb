package engine

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func jsonField() *Field {
	return &Field{Name: "doc", Type: FieldTypeJSON, Nullable: true}
}

func TestEncodeFieldValue_JSON(t *testing.T) {
	var nilMap map[string]interface{}
	var nilPtr *struct{}
	tests := []struct {
		name  string
		value interface{}
		want  interface{} // json.RawMessage, or nil for SQL NULL
	}{
		{"nil is SQL NULL", nil, nil},
		{"typed nil map is SQL NULL", nilMap, nil},
		{"typed nil pointer is SQL NULL", nilPtr, nil},
		{"raw null is JSON null", json.RawMessage("null"), json.RawMessage("null")},
		{"raw object passes as is", json.RawMessage(`{"b": 1, "a": 2}`), json.RawMessage(`{"b": 1, "a": 2}`)},
		{"Go string is a JSON string", "hello", json.RawMessage(`"hello"`)},
		{"[]byte is encoded, not raw", []byte("{}"), json.RawMessage(`"e30="`)},
		{"map", map[string]int{"a": 1}, json.RawMessage(`{"a":1}`)},
		{"number", 3, json.RawMessage(`3`)},
		{"bool", true, json.RawMessage(`true`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EncodeFieldValue(jsonField(), tt.value)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if tt.want == nil {
				if got != nil {
					t.Fatalf("got %#v, want nil", got)
				}
				return
			}
			raw, ok := got.(json.RawMessage)
			if !ok || string(raw) != string(tt.want.(json.RawMessage)) {
				t.Fatalf("got %#v, want %s", got, tt.want)
			}
		})
	}
}

func TestEncodeFieldValue_JSONErrors(t *testing.T) {
	_, err := EncodeFieldValue(jsonField(), json.RawMessage(`{"a":`))
	var format *FieldFormatError
	if !errors.As(err, &format) || format.Field != "doc" {
		t.Fatalf("invalid raw JSON: got %v", err)
	}

	_, err = EncodeFieldValue(jsonField(), make(chan int))
	var mismatch *TypeMismatchError
	if !errors.As(err, &mismatch) || mismatch.ExpectedType != "json" {
		t.Fatalf("unencodable value: got %v", err)
	}
}

func TestEncodeFieldValue_JSONArray(t *testing.T) {
	field := &Field{Name: "docs", Type: FieldType{Kind: "Array", Param: "Json"}}

	got, err := EncodeFieldValue(field, []interface{}{"s", nil, json.RawMessage("null"), map[string]int{"a": 1}})
	if err != nil {
		t.Fatal(err)
	}
	elems := got.([]interface{})
	if string(elems[0].(json.RawMessage)) != `"s"` || elems[1] != nil ||
		string(elems[2].(json.RawMessage)) != "null" || string(elems[3].(json.RawMessage)) != `{"a":1}` {
		t.Fatalf("got %#v", elems)
	}

	var nilSlice []int
	if got, err := EncodeFieldValue(field, nilSlice); err != nil || got != nil {
		t.Fatalf("nil slice: got %#v, %v", got, err)
	}
	if got, err := EncodeFieldValue(field, [2]int{1, 2}); err != nil || len(got.([]interface{})) != 2 {
		t.Fatalf("array: got %#v, %v", got, err)
	}

	var mismatch *TypeMismatchError
	if _, err := EncodeFieldValue(field, "not a slice"); !errors.As(err, &mismatch) {
		t.Fatalf("non-slice: got %v", err)
	}
	if _, err := EncodeFieldValue(field, []interface{}{json.RawMessage("{")}); err == nil {
		t.Fatal("invalid element: want an error")
	}
}

func TestEncodeFieldValue_OtherTypesPassThrough(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		field *Field
		value interface{}
	}{
		{&Field{Type: FieldTypeInt}, int64(1)},
		{&Field{Type: FieldTypeTimestamp}, now},
		{&Field{Type: FieldTypeDate}, now},
		{&Field{Type: FieldTypeString}, "x"},
		{&Field{Type: FieldType{Kind: "Array", Param: "Date"}}, []time.Time{now}},
		{nil, "unknown field"},
	} {
		got, err := EncodeFieldValue(tc.field, tc.value)
		if err != nil {
			t.Fatal(err)
		}
		if _, isSlice := tc.value.([]time.Time); isSlice {
			continue
		}
		if got != tc.value {
			t.Fatalf("got %#v, want %#v", got, tc.value)
		}
	}
}

func TestIsJSONNull(t *testing.T) {
	jsonb := func(format int16) pgconn.FieldDescription {
		return pgconn.FieldDescription{DataTypeOID: pgtype.JSONBOID, Format: format}
	}
	jsonText := pgconn.FieldDescription{DataTypeOID: pgtype.JSONOID, Format: pgtype.TextFormatCode}
	text := pgconn.FieldDescription{DataTypeOID: pgtype.TextOID, Format: pgtype.TextFormatCode}

	tests := []struct {
		name  string
		field pgconn.FieldDescription
		raw   []byte
		want  bool
	}{
		{"SQL NULL", jsonb(pgtype.BinaryFormatCode), nil, false},
		{"jsonb binary null", jsonb(pgtype.BinaryFormatCode), []byte("\x01null"), true},
		{"jsonb binary object", jsonb(pgtype.BinaryFormatCode), []byte("\x01{}"), false},
		{"jsonb binary bad version", jsonb(pgtype.BinaryFormatCode), []byte("\x02null"), false},
		{"jsonb binary empty", jsonb(pgtype.BinaryFormatCode), []byte{}, false},
		{"jsonb text null", jsonb(pgtype.TextFormatCode), []byte("null"), true},
		{"json text null with spaces", jsonText, []byte(" null "), true},
		{"json string \"null\"", jsonText, []byte(`"null"`), false},
		{"text column", text, []byte("null"), false},
	}
	for _, tt := range tests {
		if got := isJSONNull(tt.field, tt.raw); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
