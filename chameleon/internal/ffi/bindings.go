package ffi

/*
#cgo linux LDFLAGS: -L/usr/local/lib -Wl,-rpath,/usr/local/lib -lchameleon
#cgo darwin LDFLAGS: -L/usr/local/lib -L/opt/homebrew/lib -Wl,-rpath,/usr/local/lib -Wl,-rpath,/opt/homebrew/lib -lchameleon
#include <stdlib.h>

// Forward declarations
const char* generate_mutation_sql(const char*, const char*);
const char* set_schema_cache(const char*);
const char* clear_schema_cache(void);
typedef enum {
    CHAMELEON_OK = 0,
    CHAMELEON_PARSE_ERROR = 1,
    CHAMELEON_VALIDATION_ERROR = 2,
    CHAMELEON_INTERNAL_ERROR = 3,
} ChameleonResult;

char* chameleon_parse_schema(const char* input, char** error_out);
ChameleonResult chameleon_validate_schema(const char* schema_json, char** error_out);
void chameleon_free_string(char* s);
const char* chameleon_version(void);
extern int chameleon_generate_sql(const char* query_json, const char* schema_json, char** error_out);
extern int chameleon_generate_migration(const char* schema_json, char** error_out);
char* chameleon_runtime_schema(const char* input, char** error_out);
char* chameleon_quote_ident(const char* input, char** error_out);
char* chameleon_entity_to_table(const char* entity_name, char** error_out);
char* chameleon_table_to_entity(const char* table_name, char** error_out);
char* chameleon_exact_table(const char* input, char** error_out);
char* chameleon_diff_observed(const char* input, char** error_out);
char* chameleon_schema_digest(const char* source, char** error_out);
*/
import "C"
import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"
)

// Result codes
const (
	ResultOk              = C.CHAMELEON_OK
	ResultParseError      = C.CHAMELEON_PARSE_ERROR
	ResultValidationError = C.CHAMELEON_VALIDATION_ERROR
	ResultInternalError   = C.CHAMELEON_INTERNAL_ERROR
)

// ParseSchema calls Rust FFI to parse a schema string into JSON
func ParseSchema(input string) (string, error) {
	cInput := C.CString(input)
	defer C.free(unsafe.Pointer(cInput))

	var cError *C.char
	defer func() {
		if cError != nil {
			C.chameleon_free_string(cError)
		}
	}()

	cResult := C.chameleon_parse_schema(cInput, &cError)

	if cResult == nil {
		if cError != nil {
			return "", errors.New(C.GoString(cError))
		}
		return "", errors.New("unknown parse error")
	}

	defer C.chameleon_free_string(cResult)
	return C.GoString(cResult), nil
}

// ValidateSchema calls Rust FFI to validate a schema JSON
func ValidateSchema(schemaJSON string) error {
	cJSON := C.CString(schemaJSON)
	defer C.free(unsafe.Pointer(cJSON))

	var cError *C.char
	defer func() {
		if cError != nil {
			C.chameleon_free_string(cError)
		}
	}()

	result := C.chameleon_validate_schema(cJSON, &cError)

	if result != ResultOk {
		if cError != nil {
			return errors.New(C.GoString(cError))
		}
		return errors.New("validation failed")
	}

	return nil
}

// ValidateSchemaRaw validates schema and returns structured JSON errors
func ValidateSchemaRaw(schemaInput string) (string, error) {
	cInput := C.CString(schemaInput)
	defer C.free(unsafe.Pointer(cInput))
	var cError *C.char
	defer func() {
		if cError != nil {
			C.chameleon_free_string(cError)
		}
	}()

	result := C.chameleon_validate_schema(cInput, &cError)

	if cError != nil {
		errMsg := C.GoString(cError)
		if debugEnabled() {
			fmt.Fprintf(os.Stderr, "DEBUG ValidateSchemaRaw: result=%d, errMsg=%q\n", result, errMsg)
		}
		if result == ResultOk {
			return errMsg, nil
		}
		return errMsg, errors.New("validation failed")
	}

	if debugEnabled() {
		fmt.Fprintf(os.Stderr, "DEBUG ValidateSchemaRaw: cError is nil, result=%d\n", result)
	}
	return "", errors.New("unknown error")
}

func debugEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CHAMELEON_DEBUG"))) {
	case "1", "true", "sql", "trace", "explain":
		return true
	default:
		return false
	}
}

// Version returns the Rust core library version
func Version() string {
	cVersion := C.chameleon_version()
	return C.GoString(cVersion)
}

// GenerateSQL calls the Rust SQL generator
// Takes query JSON and schema JSON, returns GeneratedSQL JSON
func GenerateSQL(queryJSON string, schemaJSON string) (string, error) {
	cQuery := C.CString(queryJSON)
	defer C.free(unsafe.Pointer(cQuery))

	cSchema := C.CString(schemaJSON)
	defer C.free(unsafe.Pointer(cSchema))

	var errorOut *C.char

	result := C.chameleon_generate_sql(cQuery, cSchema, &errorOut)

	if result != 0 {
		if errorOut != nil {
			errMsg := C.GoString(errorOut)
			C.chameleon_free_string(errorOut)
			return "", fmt.Errorf("%s", errMsg)
		}
		return "", fmt.Errorf("SQL generation failed with code %d", result)
	}

	// On success, error_out contains the result JSON
	if errorOut == nil {
		return "", fmt.Errorf("SQL generation returned null")
	}

	output := C.GoString(errorOut)
	C.chameleon_free_string(errorOut)
	return output, nil
}

// GenerateMigration calls the Rust migration generator
func GenerateMigration(schemaJSON string) (string, error) {
	cSchema := C.CString(schemaJSON)
	defer C.free(unsafe.Pointer(cSchema))

	var errorOut *C.char

	result := C.chameleon_generate_migration(cSchema, &errorOut)

	if result != 0 {
		if errorOut != nil {
			errMsg := C.GoString(errorOut)
			C.chameleon_free_string(errorOut)
			return "", fmt.Errorf("%s", errMsg)
		}
		return "", fmt.Errorf("migration generation failed with code %d", result)
	}

	if errorOut == nil {
		return "", fmt.Errorf("migration generation returned null")
	}

	output := C.GoString(errorOut)
	C.chameleon_free_string(errorOut)
	return output, nil
}

// EntityToTable returns the table name of an entity under the one naming rule,
// implemented in the Rust core (chameleon-core/src/sql/naming.rs, E1-17):
// OrderItem -> order_items, Person -> people, HTTPServer -> http_servers.
//
// The result is not validated as an identifier; quote it with
// engine.QuoteIdent before it reaches SQL.
func EntityToTable(entityName string) (string, error) {
	return stringCall(entityName, "name", func(in *C.char, errOut **C.char) *C.char {
		return C.chameleon_entity_to_table(in, errOut)
	})
}

// RuntimeSchema returns the storage names and primary keys resolved by Rust.
func RuntimeSchema(schema string) (string, error) {
	return stringCall(schema, "schema", func(in *C.char, errOut **C.char) *C.char {
		return C.chameleon_runtime_schema(in, errOut)
	})
}

// QuoteIdent renders one storage identifier in the core.
func QuoteIdent(name string) (string, error) {
	return stringCall(name, "identifier", func(in *C.char, errOut **C.char) *C.char {
		return C.chameleon_quote_ident(in, errOut)
	})
}

// TableToEntity returns a suggested entity name for an existing table, the
// best-effort inverse of EntityToTable (order_items -> OrderItem). Acronyms
// are not recovered (http_servers -> HttpServer).
func TableToEntity(tableName string) (string, error) {
	return stringCall(tableName, "name", func(in *C.char, errOut **C.char) *C.char {
		return C.chameleon_table_to_entity(in, errOut)
	})
}

// ExactTable returns the table name under naming exact.
func ExactTable(entity string) (string, error) {
	return stringCall(entity, "entity", func(in *C.char, errOut **C.char) *C.char { return C.chameleon_exact_table(in, errOut) })
}

// DiffObserved compares a JSON request containing source and storage using the core.
func DiffObserved(request string) (string, error) {
	return stringCall(request, "catalog comparison", func(in *C.char, errOut **C.char) *C.char { return C.chameleon_diff_observed(in, errOut) })
}

// SchemaDigestPrefix starts every canonical digest of the current format.
const SchemaDigestPrefix = "chm2:sha256:"

// SchemaDigest returns the canonical digest of a schema, implemented in the
// Rust core (chameleon-core/src/canonical, ADR-0005):
// "chm2:sha256:<64 hex digits>". Two schemas that differ only in formatting,
// comments or declaration order share it.
//
// source is .cham text. The error says why there is no digest: the schema
// does not parse, does not type-check or has no canonical form.
//
// A digest identifies content; it is not a signature.
func SchemaDigest(source string) (string, error) {
	return stringCall(source, "schema", func(in *C.char, errOut **C.char) *C.char {
		return C.chameleon_schema_digest(in, errOut)
	})
}

// stringCall passes input to a Rust function that returns a new string, and
// frees what it returns. A Go string may contain NUL bytes, which C would
// silently truncate, so such input is rejected here. what names the input
// in error messages.
func stringCall(input, what string, call func(*C.char, **C.char) *C.char) (string, error) {
	if strings.IndexByte(input, 0) >= 0 {
		return "", fmt.Errorf("%s contains a NUL byte", what)
	}

	cInput := C.CString(input)
	defer C.free(unsafe.Pointer(cInput))

	var cError *C.char
	cResult := call(cInput, &cError)
	if cError != nil {
		defer C.chameleon_free_string(cError)
	}
	if cResult == nil {
		if cError != nil {
			return "", errors.New(C.GoString(cError))
		}
		return "", fmt.Errorf("%s: the core returned no result", what)
	}
	defer C.chameleon_free_string(cResult)
	return C.GoString(cResult), nil
}

// GenerateMutationSQL calls Rust FFI to generate mutation SQL
// If schemaJSON is "", uses cached schema from previous SetSchemaCache call
func GenerateMutationSQL(mutationJSON string, schemaJSON string) string {
	if strings.ContainsRune(mutationJSON, 0) || strings.ContainsRune(schemaJSON, 0) {
		return `{"valid":false,"error":"invalid JSON input"}`
	}
	mutation := C.CString(mutationJSON)
	defer C.free(unsafe.Pointer(mutation))
	var schema *C.char
	if schemaJSON != "" {
		schema = C.CString(schemaJSON)
		defer C.free(unsafe.Pointer(schema))
	}
	return mutationResult(C.generate_mutation_sql(mutation, schema))
}

// SetSchemaCache sets the process-wide schema for explicit cached calls.
func SetSchemaCache(schemaJSON string) string {
	if strings.ContainsRune(schemaJSON, 0) {
		return `{"valid":false,"error":"invalid schema input"}`
	}
	schema := C.CString(schemaJSON)
	defer C.free(unsafe.Pointer(schema))
	return mutationResult(C.set_schema_cache(schema))
}

func ClearSchemaCache() string { return mutationResult(C.clear_schema_cache()) }

func mutationResult(result *C.char) string {
	if result == nil {
		return `{"valid":false,"error":"empty response from core"}`
	}
	defer C.chameleon_free_string(result)
	return C.GoString(result)
}
