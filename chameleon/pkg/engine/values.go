package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Value conversions between Go and the database for the types of ADR-0016
// (docs/types.md, "Values in the Go runtime").
//
// pgx alone does not meet the json contract: it sends a Go string or []byte
// to a JSONB column as raw JSON text, so "hello" would be rejected as invalid
// JSON, and a typed nil (a nil map) becomes the JSON value null. On read it
// decodes the JSON value null to nil, the same as SQL NULL. EncodeFieldValue
// and RowValues close those gaps; the other types pass through unchanged.

// jsonNull is the JSON value null, as written and read for a json field.
var jsonNull = json.RawMessage("null")

// EncodeFieldValue converts a value written to field into the argument passed
// to the driver.
//
// For json: nil and typed nils (a nil map, slice or pointer) are SQL NULL;
// json.RawMessage is passed as is after a validity check, so
// json.RawMessage("null") writes the JSON value null; anything else is
// encoded with encoding/json. For [json], each element is encoded the same
// way. Other types are returned unchanged.
func EncodeFieldValue(field *Field, value interface{}) (interface{}, error) {
	if field == nil || value == nil {
		return value, nil
	}
	switch {
	case field.Type.Kind == "Json":
		return encodeJSONValue(field.Name, value)
	case field.Type.Kind == "Array" && field.Type.Param == "Json":
		return encodeJSONArray(field.Name, value)
	default:
		return value, nil
	}
}

func encodeJSONValue(fieldName string, value interface{}) (interface{}, error) {
	if raw, ok := value.(json.RawMessage); ok {
		if !json.Valid(raw) {
			return nil, &FieldFormatError{
				Field:      fieldName,
				Format:     "JSON",
				Value:      "(invalid json.RawMessage)",
				Suggestion: "Pass valid JSON text in json.RawMessage, or a Go value to encode",
			}
		}
		return raw, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, &TypeMismatchError{
			Field:        fieldName,
			ExpectedType: "json",
			ReceivedType: fmt.Sprintf("%T", value),
			Value:        nil,
			Suggestion:   "Pass a value encoding/json can encode: " + err.Error(),
		}
	}
	// A typed nil (nil map, slice or pointer) is the absence of a value, as
	// an untyped nil is; only json.RawMessage("null") writes JSON null.
	if bytes.Equal(encoded, jsonNull) {
		return nil, nil
	}
	return json.RawMessage(encoded), nil
}

func encodeJSONArray(fieldName string, value interface{}) (interface{}, error) {
	v := reflect.ValueOf(value)
	if v.Kind() != reflect.Slice && v.Kind() != reflect.Array {
		return nil, &TypeMismatchError{
			Field:        fieldName,
			ExpectedType: "[json]",
			ReceivedType: fmt.Sprintf("%T", value),
			Value:        nil,
			Suggestion:   "Pass a slice; each element is one JSON value",
		}
	}
	if v.Kind() == reflect.Slice && v.IsNil() {
		return nil, nil
	}
	out := make([]interface{}, v.Len())
	for i := range out {
		elem := v.Index(i).Interface()
		if elem == nil {
			continue
		}
		encoded, err := encodeJSONValue(fieldName, elem)
		if err != nil {
			return nil, err
		}
		out[i] = encoded
	}
	return out, nil
}

// RowValues returns the values of the current row, like rows.Values, except
// that a json or jsonb column holding the JSON value null reads back as
// json.RawMessage("null"), so it differs from SQL NULL (nil).
func RowValues(rows pgx.Rows) ([]interface{}, error) {
	values, err := rows.Values()
	if err != nil {
		return nil, err
	}
	raw := rows.RawValues()
	fields := rows.FieldDescriptions()
	for i := range values {
		if values[i] == nil && i < len(raw) && i < len(fields) && isJSONNull(fields[i], raw[i]) {
			values[i] = jsonNull
		}
	}
	return values, nil
}

// isJSONNull reports whether a raw column value is the JSON value null (not
// SQL NULL, which has no bytes).
func isJSONNull(field pgconn.FieldDescription, raw []byte) bool {
	if raw == nil {
		return false
	}
	switch field.DataTypeOID {
	case pgtype.JSONBOID:
		// The binary format of jsonb starts with a version byte (1).
		if field.Format == pgtype.BinaryFormatCode {
			if len(raw) == 0 || raw[0] != 1 {
				return false
			}
			raw = raw[1:]
		}
	case pgtype.JSONOID:
	default:
		return false
	}
	return bytes.Equal(bytes.TrimSpace(raw), jsonNull)
}
