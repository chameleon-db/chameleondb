use std::ffi::{CStr, CString};
use std::os::raw::c_char;
use std::ptr;

use crate::ast::Schema;
use crate::parser::parse_schema;
use crate::ChameleonError;
use lazy_static::lazy_static;
use serde_json::Value;
use std::sync::Mutex;

lazy_static! {
    static ref CACHED_SCHEMA: Mutex<Option<Schema>> = Mutex::new(None);
}

/// Result code for FFI functions
#[repr(C)]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ChameleonResult {
    Ok = 0,
    ParseError = 1,
    ValidationError = 2,
    InternalError = 3,
}

/// Parse a schema from a string and return JSON representation
///
/// # Safety
/// - `input` must be a valid null-terminated C string
/// - Caller must free the returned string with `chameleon_free_string`
/// - Returns NULL on error, check `error_out` for details
#[no_mangle]
pub unsafe extern "C" fn chameleon_parse_schema(
    input: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    if input.is_null() {
        set_error(error_out, "Input string is null");
        return ptr::null_mut();
    }

    let input_str = match CStr::from_ptr(input).to_str() {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Invalid UTF-8: {}", e));
            return ptr::null_mut();
        }
    };

    let schema = match parse_schema_caught(input_str) {
        Ok(s) => s,
        Err(e) => {
            let json = serde_json::to_string(&e).unwrap_or_else(|_| {
                r#"{"kind":"InternalError","data":{"message":"Failed to serialize error"}}"#
                    .to_string()
            });
            set_error(error_out, &json);
            return ptr::null_mut();
        }
    };

    let json = match serde_json::to_string_pretty(&schema) {
        Ok(j) => j,
        Err(e) => {
            set_error(error_out, &format!("JSON serialization error: {}", e));
            return ptr::null_mut();
        }
    };

    match CString::new(json) {
        Ok(c_str) => c_str.into_raw(),
        Err(e) => {
            set_error(error_out, &format!("CString conversion error: {}", e));
            ptr::null_mut()
        }
    }
}

use serde::Serialize;

/// Structured validation error for JSON output
#[derive(Serialize)]
struct ValidationErrorJson {
    kind: String,
    message: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    line: Option<usize>,
    #[serde(skip_serializing_if = "Option::is_none")]
    column: Option<usize>,
    #[serde(skip_serializing_if = "Option::is_none")]
    snippet: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    suggestion: Option<String>,
}

/// Structured validation result for JSON output
#[derive(Serialize)]
struct ValidationResultJson {
    valid: bool,
    errors: Vec<ValidationErrorJson>,
}

/// Validate a schema (checks relations, constraints, etc.)
/// Returns JSON with structured errors
///
/// # Safety
///
/// - `input` must be null or point to a NUL-terminated string that stays valid
///   for the whole call. It is only read. A null pointer or invalid UTF-8 gives
///   `InternalError`.
/// - `error_out` must be null or point to a writable `*mut c_char`. The result
///   (a JSON document) is returned through it, so a null `error_out` gives
///   `InternalError`. On `Ok`, `ValidationError`, `ParseError` and on most
///   errors the pointer is set to a string owned by this library; the caller
///   must release it with [`chameleon_free_string`] exactly once.
#[no_mangle]
pub unsafe extern "C" fn chameleon_validate_schema(
    input: *const c_char,
    error_out: *mut *mut c_char,
) -> ChameleonResult {
    if input.is_null() {
        set_error(error_out, "Input is null");
        return ChameleonResult::InternalError;
    }
    // The result is returned through `error_out`; without it there is
    // nowhere to put it.
    if error_out.is_null() {
        return ChameleonResult::InternalError;
    }

    let c_str = match CStr::from_ptr(input).to_str() {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Invalid UTF-8: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let mut validation_errors: Vec<ValidationErrorJson> = Vec::new();

    match parse_schema_caught(c_str) {
        Ok(schema) => {
            let result = match std::panic::catch_unwind(|| crate::typechecker::type_check(&schema))
            {
                Ok(result) => result,
                Err(_) => {
                    set_error(error_out, "Internal error while checking the schema");
                    return ChameleonResult::InternalError;
                }
            };

            if result.errors.is_empty() {
                let result_json = ValidationResultJson {
                    valid: true,
                    errors: vec![],
                };

                let json = serde_json::to_string(&result_json)
                    .unwrap_or_else(|_| r#"{"valid":true,"errors":[]}"#.to_string());

                match CString::new(json) {
                    Ok(c_str) => {
                        *error_out = c_str.into_raw();
                        ChameleonResult::Ok
                    }
                    Err(_) => {
                        set_error(error_out, "Failed to convert JSON to C string");
                        ChameleonResult::InternalError
                    }
                }
            } else {
                for err in result.errors {
                    let position = err
                        .offset(&schema)
                        .map(|offset| crate::parser::offset_to_position(c_str, offset));
                    validation_errors.push(ValidationErrorJson {
                        kind: "ValidationError".to_string(),
                        message: err.to_string(),
                        line: position.map(|p| p.0),
                        column: position.map(|p| p.1),
                        snippet: position.map(|(l, c)| crate::parser::extract_snippet(c_str, l, c)),
                        suggestion: None,
                    });
                }

                let result_json = ValidationResultJson {
                    valid: false,
                    errors: validation_errors,
                };

                let json = serde_json::to_string(&result_json)
                    .unwrap_or_else(|_| r#"{"valid":false,"errors":[]}"#.to_string());

                match CString::new(json) {
                    Ok(c_str) => {
                        *error_out = c_str.into_raw();
                        ChameleonResult::ValidationError
                    }
                    Err(_) => {
                        set_error(error_out, "Failed to convert JSON to C string");
                        ChameleonResult::InternalError
                    }
                }
            }
        }
        Err(e) => {
            match &e {
                ChameleonError::ParseError(detail) => {
                    validation_errors.push(ValidationErrorJson {
                        kind: "ParseError".to_string(),
                        message: detail.message.clone(),
                        line: Some(detail.line),
                        column: Some(detail.column),
                        snippet: detail.snippet.clone(),
                        suggestion: detail.suggestion.clone(),
                    });
                }
                _ => {
                    validation_errors.push(ValidationErrorJson {
                        kind: "ParseError".to_string(),
                        message: e.to_string(),
                        line: None,
                        column: None,
                        snippet: None,
                        suggestion: None,
                    });
                }
            }

            let result_json = ValidationResultJson {
                valid: false,
                errors: validation_errors,
            };

            let json = serde_json::to_string(&result_json)
                .unwrap_or_else(|_| r#"{"valid":false,"errors":[]}"#.to_string());

            match CString::new(json) {
                Ok(c_str) => {
                    *error_out = c_str.into_raw();
                    ChameleonResult::ParseError
                }
                Err(_) => {
                    set_error(error_out, "Failed to convert JSON to C string");
                    ChameleonResult::InternalError
                }
            }
        }
    }
}

/// Free a string allocated by Rust
///
/// # Safety
///
/// `s` must be null or a pointer previously returned by this library through an
/// output parameter (for example `error_out`), and it must not have been freed
/// before. After the call the pointer is dangling and must not be used. Pointers
/// not allocated by this library (or freed twice) are undefined behaviour.
#[no_mangle]
pub unsafe extern "C" fn chameleon_free_string(s: *mut c_char) {
    if !s.is_null() {
        drop(CString::from_raw(s));
    }
}

/// Get the version of the library
#[no_mangle]
pub extern "C" fn chameleon_version() -> *const c_char {
    static VERSION: &str = concat!(env!("CARGO_PKG_VERSION"), "\0");
    VERSION.as_ptr() as *const c_char
}

/// Generate SQL from a query JSON + schema JSON
///
/// # Safety
///
/// - `query_json` and `schema_json` must be null or point to NUL-terminated
///   strings that stay valid for the whole call. They are only read. A null
///   pointer, invalid UTF-8 or malformed JSON gives `InternalError`.
/// - `error_out` must be null or point to a writable `*mut c_char`. The generated
///   SQL is returned through it, so a null `error_out` gives `InternalError`. When
///   the pointer is set, the string is owned by this library and the caller must
///   release it with [`chameleon_free_string`] exactly once.
#[no_mangle]
pub unsafe extern "C" fn chameleon_generate_sql(
    query_json: *const c_char,
    schema_json: *const c_char,
    error_out: *mut *mut c_char,
) -> ChameleonResult {
    if query_json.is_null() || schema_json.is_null() {
        set_error(error_out, "Query or schema JSON is null");
        return ChameleonResult::InternalError;
    }

    let query_str = match CStr::from_ptr(query_json).to_str() {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Invalid query JSON UTF-8: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let schema_str = match CStr::from_ptr(schema_json).to_str() {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Invalid schema JSON UTF-8: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let query: crate::query::Query = match serde_json::from_str(query_str) {
        Ok(q) => q,
        Err(e) => {
            set_error(error_out, &format!("Query deserialization error: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let schema: Schema = match serde_json::from_str(schema_str) {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Schema deserialization error: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let generated = match std::panic::catch_unwind(|| crate::sql::generate_sql(&query, &schema)) {
        Ok(g) => g,
        Err(_) => {
            set_error(error_out, "Internal error while generating SQL");
            return ChameleonResult::InternalError;
        }
    };
    match generated {
        Ok(generated) => {
            // The SQL is returned through `error_out`; without it there is
            // nowhere to put it.
            if error_out.is_null() {
                return ChameleonResult::InternalError;
            }
            let c_str = match serde_json::to_string(&generated)
                .ok()
                .and_then(|json| CString::new(json).ok())
            {
                Some(c) => c,
                None => {
                    set_error(error_out, "Failed to serialize the generated SQL");
                    return ChameleonResult::InternalError;
                }
            };
            *error_out = c_str.into_raw();
            ChameleonResult::Ok
        }
        Err(e) => {
            set_error(error_out, &format!("SQL generation error: {}", e));
            ChameleonResult::ValidationError
        }
    }
}

/// Generate migration SQL from a schema JSON
///
/// # Safety
///
/// - `schema_json` must be null or point to a NUL-terminated string that stays
///   valid for the whole call. It is only read. A null pointer, invalid UTF-8 or
///   malformed JSON gives `InternalError`.
/// - `error_out` must be null or point to a writable `*mut c_char`. The migration
///   SQL is returned through it, so a null `error_out` gives `InternalError`. When
///   the pointer is set, the string is owned by this library and the caller must
///   release it with [`chameleon_free_string`] exactly once.
#[no_mangle]
pub unsafe extern "C" fn chameleon_generate_migration(
    schema_json: *const c_char,
    error_out: *mut *mut c_char,
) -> ChameleonResult {
    if schema_json.is_null() {
        set_error(error_out, "Schema JSON is null");
        return ChameleonResult::InternalError;
    }

    let json_str = match CStr::from_ptr(schema_json).to_str() {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Invalid UTF-8: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let schema: Schema = match serde_json::from_str(json_str) {
        Ok(s) => s,
        Err(e) => {
            set_error(error_out, &format!("Schema deserialization error: {}", e));
            return ChameleonResult::InternalError;
        }
    };

    let generated =
        std::panic::catch_unwind(|| crate::migration::generator::generate_migration(&schema));
    let Ok(generated) = generated else {
        set_error(error_out, "Internal error while generating the migration");
        return ChameleonResult::InternalError;
    };
    match generated {
        Ok(migration) => {
            // The SQL is returned through `error_out`; without it there is
            // nowhere to put it.
            if error_out.is_null() {
                return ChameleonResult::InternalError;
            }
            match CString::new(migration.sql) {
                Ok(c_str) => {
                    *error_out = c_str.into_raw();
                    ChameleonResult::Ok
                }
                Err(_) => {
                    set_error(error_out, "Generated SQL contains a NUL byte");
                    ChameleonResult::InternalError
                }
            }
        }
        Err(e) => {
            set_error(error_out, &format!("Migration generation error: {}", e));
            ChameleonResult::ValidationError
        }
    }
}

/// Set schema cache for efficient batch operations
///
/// Call this once before batch mutations, then pass NULL for schema_json
/// in generate_mutation_sql calls to reuse the cached schema
///
/// # Safety
/// - `schema_json` must be NULL or a valid NUL-terminated C string.
/// - Never returns NULL for valid memory; the result is JSON
///   `{"valid":true}` or `{"valid":false,"error":"..."}`. Free it with
///   `chameleon_free_string`.
#[no_mangle]
pub unsafe extern "C" fn set_schema_cache(schema_json: *const c_char) -> *const c_char {
    let schema_str = match read_arg(schema_json, "Schema JSON") {
        Ok(s) => s,
        Err(message) => return json_result(error_json(&message)),
    };

    let schema: Schema = match serde_json::from_str(&schema_str) {
        Ok(s) => s,
        Err(e) => return json_result(error_json(&format!("Failed to parse schema: {}", e))),
    };

    *lock_cache() = Some(schema);
    json_result(serde_json::json!({"valid": true}))
}

/// Clear the schema cache
/// Call this after batch operations to free memory
#[no_mangle]
pub extern "C" fn clear_schema_cache() -> *const c_char {
    *lock_cache() = None;
    json_result(serde_json::json!({"valid": true}))
}

/// Generate SQL for a mutation operation
///
/// # Arguments
/// * `mutation_json` - Mutation spec: {"type":"insert|update|delete","entity":"Entity","fields":{...},"filters":{...}}
/// * `schema_json` - Schema JSON (pass NULL to use cached schema from set_schema_cache)
///
/// # Returns
/// JSON: {"valid":true,"sql":"...","params":[...]} or {"valid":false,"error":"..."}
///
/// # Safety
/// - `mutation_json` must be a valid NUL-terminated C string; NULL or invalid
///   UTF-8 returns `{"valid":false,...}`.
/// - `schema_json` must be NULL or a valid NUL-terminated C string.
/// - Free the result with `chameleon_free_string`.
#[no_mangle]
pub unsafe extern "C" fn generate_mutation_sql(
    mutation_json: *const c_char,
    schema_json: *const c_char,
) -> *const c_char {
    let mutation_str = match read_arg(mutation_json, "Mutation JSON") {
        Ok(s) => s,
        Err(message) => return json_result(error_json(&message)),
    };

    let mutation_value: Value = match serde_json::from_str(&mutation_str) {
        Ok(v) => v,
        Err(e) => return json_result(error_json(&format!("Invalid mutation JSON: {}", e))),
    };

    let schema = if schema_json.is_null() {
        match lock_cache().clone() {
            Some(s) => s,
            None => {
                return json_result(error_json(
                    "No schema provided and cache is empty. Call set_schema_cache() first or pass schema_json.",
                ))
            }
        }
    } else {
        let schema_str = match read_arg(schema_json, "Schema JSON") {
            Ok(s) => s,
            Err(message) => return json_result(error_json(&message)),
        };
        let schema: Schema = match serde_json::from_str(&schema_str) {
            Ok(s) => s,
            Err(e) => return json_result(error_json(&format!("Invalid schema JSON: {}", e))),
        };
        *lock_cache() = Some(schema.clone());
        schema
    };

    match std::panic::catch_unwind(|| {
        crate::mutation::generate_mutation_sql(&mutation_value, &schema)
    }) {
        Ok(result) => json_result(result),
        Err(_) => json_result(error_json("Internal error while generating the mutation")),
    }
}

/// Read a C string argument as an owned UTF-8 string.
///
/// # Safety
/// `ptr` must be NULL or a valid NUL-terminated C string.
unsafe fn read_arg(ptr: *const c_char, what: &str) -> Result<String, String> {
    if ptr.is_null() {
        return Err(format!("{} is null", what));
    }
    CStr::from_ptr(ptr)
        .to_str()
        .map(str::to_owned)
        .map_err(|e| format!("{} is not valid UTF-8: {}", what, e))
}

fn error_json(message: &str) -> Value {
    serde_json::json!({"valid": false, "error": message})
}

/// Allocate a C string holding `value` as JSON. JSON text never contains a
/// NUL byte, but if it did the caller still gets a valid error object.
fn json_result(value: Value) -> *const c_char {
    let text = value.to_string();
    match CString::new(text) {
        Ok(c) => c.into_raw(),
        Err(_) => CString::new(r#"{"valid":false,"error":"Result contains a NUL byte"}"#)
            .map(CString::into_raw)
            .unwrap_or(ptr::null_mut()),
    }
}

/// Lock the schema cache. A poisoned lock (a panic while it was held) is
/// recovered: the cache only holds a schema that is replaced as a whole.
fn lock_cache() -> std::sync::MutexGuard<'static, Option<Schema>> {
    CACHED_SCHEMA
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner())
}

// HELPER FUNCTION

/// Shared body of the functions that map one string to another: read
/// `input` as UTF-8, apply `f`, and return a newly allocated string, or NULL
/// with a message in `error_out`. Panics inside `f` are caught and reported
/// as errors.
unsafe fn string_call(
    input: *const c_char,
    error_out: *mut *mut c_char,
    f: fn(&str) -> Result<String, String>,
) -> *mut c_char {
    if !error_out.is_null() {
        *error_out = ptr::null_mut();
    }
    if input.is_null() {
        set_error(error_out, "Input string is null");
        return ptr::null_mut();
    }
    let text = match CStr::from_ptr(input).to_str() {
        Ok(s) => s,
        Err(_) => {
            set_error(error_out, "Input is not valid UTF-8");
            return ptr::null_mut();
        }
    };
    let result = match std::panic::catch_unwind(|| f(text)) {
        Ok(Ok(r)) => r,
        Ok(Err(message)) => {
            set_error(error_out, &message);
            return ptr::null_mut();
        }
        Err(_) => {
            set_error(error_out, "Internal error");
            return ptr::null_mut();
        }
    };
    match CString::new(result) {
        Ok(c_str) => c_str.into_raw(),
        Err(_) => {
            set_error(error_out, "Result contains a NUL byte");
            ptr::null_mut()
        }
    }
}

/// Resolve physical names and ordered key columns for a parsed schema.
///
/// # Safety
/// Same contract as chameleon_entity_to_table.
#[no_mangle]
pub unsafe extern "C" fn chameleon_runtime_schema(
    input: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(input, error_out, |raw| {
        use crate::canonical::vocabulary::{column_name, table_name};
        use std::collections::BTreeMap;
        let schema: Schema = serde_json::from_str(raw).map_err(|e| e.to_string())?;
        let mut result = BTreeMap::new();
        for entity in &schema.entities {
            let table = table_name(entity, schema.naming);
            let fields: BTreeMap<_, _> = entity
                .fields
                .keys()
                .map(|name| (name, column_name(entity, name)))
                .collect();
            let key = schema.primary_key(&entity.name).ok_or("unknown entity")?;
            if result
                .insert(
                    &entity.name,
                    serde_json::json!({"table":table,"columns":fields,"primary":key}),
                )
                .is_some()
            {
                return Err(format!("duplicate entity {}", entity.name));
            }
        }
        serde_json::to_string(&result).map_err(|e| e.to_string())
    })
}

/// Render one physical identifier, preserving case (ADR-0017).
///
/// # Safety
/// Same contract as chameleon_entity_to_table.
#[no_mangle]
pub unsafe extern "C" fn chameleon_quote_ident(
    input: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(input, error_out, |name| {
        crate::sql::naming::quote_ident(name).ok_or_else(|| "invalid identifier".into())
    })
}

fn entity_to_table(name: &str) -> Result<String, String> {
    Ok(crate::sql::naming::entity_to_table(name))
}

fn table_to_entity(name: &str) -> Result<String, String> {
    Ok(crate::sql::naming::table_to_entity(name))
}

/// Resolve the exact naming policy without applying pluralization.
///
/// # Safety
/// Same contract as chameleon_entity_to_table.
#[no_mangle]
pub unsafe extern "C" fn chameleon_exact_table(
    input: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(input, error_out, |name| {
        Ok(crate::sql::naming::pascal_to_snake(name))
    })
}

/// Compare a DSL declaration with a catalog projection, ignoring logical names.
///
/// # Safety
/// Same contract as chameleon_entity_to_table.
#[no_mangle]
pub unsafe extern "C" fn chameleon_diff_observed(
    input: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(input, error_out, |raw| {
        use crate::canonical::{canonicalize_source, diff_schema, DiffMode, Storage};
        #[derive(serde::Deserialize)]
        struct Request {
            source: String,
            storage: Storage,
        }
        let request: Request = serde_json::from_str(raw).map_err(|e| e.to_string())?;
        let declared = canonicalize_source(&request.source).map_err(|e| e.to_string())?;
        let observed = crate::canonical::CanonicalSchema {
            storage: request.storage,
            ..declared.clone()
        };
        let differences = diff_schema(&declared, &observed, DiffMode::Observed);
        Ok(differences
            .iter()
            .map(ToString::to_string)
            .collect::<Vec<_>>()
            .join("\n"))
    })
}

fn schema_digest(source: &str) -> Result<String, String> {
    crate::canonical::canonicalize_source(source)
        .map(|c| c.digest().to_string())
        .map_err(|e| e.to_string())
}

/// Table name of an entity, under the one naming rule (`sql::naming`,
/// E1-17): `OrderItem` -> `order_items`, `Person` -> `people`.
///
/// The result is not validated as an identifier; callers quote it with
/// their identifier check before it reaches SQL.
///
/// # Safety
/// - `entity_name` must be NULL or a valid NUL-terminated C string.
/// - `error_out` may be NULL. When not NULL, it is set to NULL on success and
///   to an error message on failure.
/// - Returns NULL on error (NULL input, invalid UTF-8). Free a non-NULL
///   result and any error message with `chameleon_free_string`.
#[no_mangle]
pub unsafe extern "C" fn chameleon_entity_to_table(
    entity_name: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(entity_name, error_out, entity_to_table)
}

/// Suggested entity name for an existing table, the best-effort inverse of
/// `chameleon_entity_to_table` (`order_items` -> `OrderItem`). Used by
/// introspection.
///
/// # Safety
/// Same contract as `chameleon_entity_to_table`.
#[no_mangle]
pub unsafe extern "C" fn chameleon_table_to_entity(
    table_name: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(table_name, error_out, table_to_entity)
}

/// Canonical digest of a schema, `chm2:sha256:<64 hex>` (ADR-0005): the
/// identity of what the schema means, independent of formatting, comments
/// and declaration order. `source` is `.cham` text; it is parsed, type-checked
/// and canonicalized.
///
/// A digest identifies content. It is not a signature: whoever can rewrite a
/// schema can also recompute its digest.
///
/// # Safety
/// - `source` must be NULL or a valid NUL-terminated C string.
/// - `error_out` may be NULL. When not NULL, it is set to NULL on success and
///   to an error message on failure (NULL input, invalid UTF-8, or a schema
///   that does not parse, does not type-check or has no canonical form).
/// - Returns NULL on error. Free a non-NULL result and any error message with
///   `chameleon_free_string`.
#[no_mangle]
pub unsafe extern "C" fn chameleon_schema_digest(
    source: *const c_char,
    error_out: *mut *mut c_char,
) -> *mut c_char {
    string_call(source, error_out, schema_digest)
}

/// `parse_schema`, with a panic reported as an internal error: no panic may
/// cross the FFI boundary.
fn parse_schema_caught(input: &str) -> Result<Schema, ChameleonError> {
    std::panic::catch_unwind(|| parse_schema(input)).unwrap_or_else(|_| {
        Err(ChameleonError::InternalError {
            message: "Internal error while parsing the schema".to_string(),
        })
    })
}

unsafe fn set_error(error_out: *mut *mut c_char, message: &str) {
    if !error_out.is_null() {
        if let Ok(c_str) = CString::new(message) {
            *error_out = c_str.into_raw();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ffi::CString;

    /// Call a naming function and return (result, error), freeing both.
    fn naming(
        f: unsafe extern "C" fn(*const c_char, *mut *mut c_char) -> *mut c_char,
        input: *const c_char,
    ) -> (Option<String>, Option<String>) {
        let mut err: *mut c_char = ptr::null_mut();
        unsafe {
            let out = f(input, &mut err);
            let take = |p: *mut c_char| {
                if p.is_null() {
                    None
                } else {
                    let s = CStr::from_ptr(p).to_string_lossy().into_owned();
                    chameleon_free_string(p);
                    Some(s)
                }
            };
            (take(out), take(err))
        }
    }

    #[test]
    fn observed_storage_ffi_reports_real_differences() {
        let name = CString::new("OrderItem").unwrap();
        assert_eq!(
            naming(chameleon_exact_table, name.as_ptr()),
            (Some("order_item".into()), None)
        );
        let request = CString::new(
            r#"{"source":"entity Item { id: int primary, }","storage":{"tables":[]}}"#,
        )
        .unwrap();
        let (out, err) = naming(chameleon_diff_observed, request.as_ptr());
        assert!(err.is_none());
        assert!(out.unwrap().contains("items"));
        let malformed = CString::new("{}").unwrap();
        assert!(naming(chameleon_diff_observed, malformed.as_ptr())
            .1
            .is_some());
    }

    #[test]
    fn test_entity_to_table_ffi() {
        let name = CString::new("OrderItem").unwrap();
        assert_eq!(
            naming(chameleon_entity_to_table, name.as_ptr()),
            (Some("order_items".to_string()), None)
        );
        let name = CString::new("Person").unwrap();
        assert_eq!(
            naming(chameleon_entity_to_table, name.as_ptr())
                .0
                .as_deref(),
            Some("people")
        );
    }

    #[test]
    fn test_table_to_entity_ffi() {
        let name = CString::new("order_items").unwrap();
        assert_eq!(
            naming(chameleon_table_to_entity, name.as_ptr()),
            (Some("OrderItem".to_string()), None)
        );
    }

    #[test]
    fn test_naming_ffi_null_input_returns_error() {
        for f in [
            chameleon_entity_to_table,
            chameleon_table_to_entity,
            chameleon_quote_ident,
            chameleon_exact_table,
            chameleon_diff_observed,
            chameleon_schema_digest,
        ] {
            let (out, err) = naming(f, ptr::null());
            assert!(out.is_none());
            assert_eq!(err.as_deref(), Some("Input string is null"));
        }
    }

    #[test]
    fn test_naming_ffi_invalid_utf8_returns_error() {
        let bytes: &[u8] = &[b'U', 0xff, 0xfe, 0];
        for f in [
            chameleon_entity_to_table,
            chameleon_table_to_entity,
            chameleon_quote_ident,
            chameleon_exact_table,
            chameleon_diff_observed,
            chameleon_schema_digest,
        ] {
            let (out, err) = naming(f, bytes.as_ptr() as *const c_char);
            assert!(out.is_none());
            assert_eq!(err.as_deref(), Some("Input is not valid UTF-8"));
        }
    }

    #[test]
    fn test_naming_ffi_accepts_null_error_out() {
        unsafe {
            assert!(chameleon_entity_to_table(ptr::null(), ptr::null_mut()).is_null());
            let name = CString::new("User").unwrap();
            let out = chameleon_entity_to_table(name.as_ptr(), ptr::null_mut());
            assert!(!out.is_null());
            assert_eq!(CStr::from_ptr(out).to_str().unwrap(), "users");
            chameleon_free_string(out);
        }
    }

    #[test]
    fn test_schema_digest_ffi_matches_the_core() {
        let source = "entity User {\n    id: uuid primary,\n    email: string unique,\n}\n";
        let expected = crate::canonical::canonicalize_source(source)
            .unwrap()
            .digest();
        let input = CString::new(source).unwrap();
        let (out, err) = naming(chameleon_schema_digest, input.as_ptr());
        assert_eq!(err, None);
        assert_eq!(out.as_deref(), Some(expected.as_str()));
        assert!(out.unwrap().starts_with("chm2:sha256:"));

        // Formatting and comments do not change the digest.
        let reformatted =
            CString::new("// users\nentity User { email: string unique, id: uuid primary, }")
                .unwrap();
        assert_eq!(
            naming(chameleon_schema_digest, reformatted.as_ptr())
                .0
                .as_deref(),
            Some(expected.as_str())
        );
    }

    #[test]
    fn test_schema_digest_ffi_reports_schemas_without_canonical_form() {
        for (source, message) in [
            ("entity {", "does not parse"),
            ("entity A { id: uuid primary, b: Missing, }", "not valid"),
            (
                "entity A { id: uuid primary, s: string default \"C:\\p\", }",
                "Unknown escape",
            ),
            ("", ""),
        ] {
            let input = CString::new(source).unwrap();
            let (out, err) = naming(chameleon_schema_digest, input.as_ptr());
            if source.is_empty() {
                // An empty schema is valid and has a digest.
                assert!(out.is_some() && err.is_none(), "{:?} {:?}", out, err);
                continue;
            }
            assert!(out.is_none(), "{}: {:?}", source, out);
            let err = err.unwrap_or_default();
            assert!(err.contains(message), "{}: {}", source, err);
        }
    }

    #[test]
    fn test_schema_digest_ffi_accepts_null_error_out_and_clears_it() {
        unsafe {
            assert!(chameleon_schema_digest(ptr::null(), ptr::null_mut()).is_null());
            let bad = CString::new("entity {").unwrap();
            assert!(chameleon_schema_digest(bad.as_ptr(), ptr::null_mut()).is_null());

            // A stale pointer in error_out is overwritten with NULL on success
            // (it is not freed: it belongs to the caller).
            let mut sentinel: c_char = 0;
            let mut stale: *mut c_char = &mut sentinel;
            let good = CString::new("entity A { id: uuid primary, }").unwrap();
            let out = chameleon_schema_digest(good.as_ptr(), &mut stale);
            assert!(!out.is_null());
            assert!(stale.is_null());
            chameleon_free_string(out);
        }
    }

    #[test]
    fn runtime_schema_keys() {
        let raw = schema_json(
            r#"naming exact; entity Pair { a:int, b:int @column("B"), primary (b,a); } entity Log { msg:string, }"#,
        );
        unsafe {
            let mut err = ptr::null_mut();
            let value = take_json(chameleon_runtime_schema(raw.as_ptr(), &mut err));
            assert!(err.is_null());
            assert_eq!(value["Pair"]["primary"], serde_json::json!(["B", "a"]));
            assert_eq!(value["Log"]["primary"], serde_json::json!([]));
            assert_eq!(value["Pair"]["table"], "pair");
            for input in [ptr::null(), c"{}".as_ptr()] {
                assert!(chameleon_runtime_schema(input, &mut err).is_null());
                assert!(!err.is_null());
                chameleon_free_string(err);
            }
        }
    }

    /// Schema JSON for `chameleon_generate_migration`, from parsed source.
    fn schema_json(source: &str) -> CString {
        let schema = crate::parser::parse_schema(source).unwrap();
        CString::new(serde_json::to_string(&schema).unwrap()).unwrap()
    }

    #[test]
    fn test_validate_schema_ffi_null_error_out_is_an_error_not_a_crash() {
        let valid = CString::new("entity A { id: uuid primary, }").unwrap();
        let invalid = CString::new("entity A { id: uuid primary, b: Missing, }").unwrap();
        unsafe {
            // Valid, invalid and unparsable schemas all report through
            // `error_out`; without it each must return an error.
            for input in [&valid, &invalid, &CString::new("entity {").unwrap()] {
                assert_eq!(
                    chameleon_validate_schema(input.as_ptr(), ptr::null_mut()),
                    ChameleonResult::InternalError
                );
            }
            let mut out: *mut c_char = ptr::null_mut();
            assert_eq!(
                chameleon_validate_schema(ptr::null(), &mut out),
                ChameleonResult::InternalError
            );
            chameleon_free_string(out);
        }
    }

    #[test]
    fn test_generate_migration_ffi_handles_null_error_out_and_nul_bytes() {
        let json = schema_json("entity Sample { id: uuid primary, s: string default \"x\", }");
        unsafe {
            assert_eq!(
                chameleon_generate_migration(json.as_ptr(), ptr::null_mut()),
                ChameleonResult::InternalError
            );

            let mut out: *mut c_char = ptr::null_mut();
            assert_eq!(
                chameleon_generate_migration(json.as_ptr(), &mut out),
                ChameleonResult::Ok
            );
            assert!(CStr::from_ptr(out)
                .to_str()
                .unwrap()
                .contains("DEFAULT 'x'"));
            chameleon_free_string(out);

            // A NUL character can reach a default through the JSON escape
            // \u0000; it is an error, not a panic.
            let with_nul = json.to_str().unwrap().replace("\"x\"", "\"a\\u0000b\"");
            let with_nul = CString::new(with_nul).unwrap();
            let mut out: *mut c_char = ptr::null_mut();
            assert_eq!(
                chameleon_generate_migration(with_nul.as_ptr(), &mut out),
                ChameleonResult::InternalError
            );
            assert_eq!(
                CStr::from_ptr(out).to_str().unwrap(),
                "Generated SQL contains a NUL byte"
            );
            chameleon_free_string(out);
        }
    }

    #[test]
    fn test_generate_migration_ffi_reports_schemas_without_canonical_form() {
        // Has-many on an entity without a primary key.
        let json = schema_json("entity O { name: string, items: [I] via o_id, }\nentity I { id: uuid primary, o_id: uuid, }");
        let mut out: *mut c_char = ptr::null_mut();
        unsafe {
            assert_eq!(
                chameleon_generate_migration(json.as_ptr(), &mut out),
                ChameleonResult::ValidationError
            );
            assert!(CStr::from_ptr(out)
                .to_str()
                .unwrap()
                .contains("primary key"));
            chameleon_free_string(out);
        }
    }

    #[test]
    fn test_string_call_catches_panics() {
        fn boom(_: &str) -> Result<String, String> {
            panic!("boom")
        }
        let input = CString::new("x").unwrap();
        let mut err: *mut c_char = ptr::null_mut();
        unsafe {
            let out = string_call(input.as_ptr(), &mut err, boom);
            assert!(out.is_null());
            assert_eq!(CStr::from_ptr(err).to_str().unwrap(), "Internal error");
            chameleon_free_string(err);
        }
    }

    #[test]
    fn test_parse_schema_success() {
        let input = CString::new(
            r#"
            entity User {
                id: uuid primary,
                email: string,
            }
        "#,
        )
        .unwrap();

        let mut error: *mut c_char = ptr::null_mut();

        unsafe {
            let result = chameleon_parse_schema(input.as_ptr(), &mut error);

            assert!(!result.is_null(), "Parse should succeed");
            assert!(error.is_null(), "No error should be set");

            let json_str = CStr::from_ptr(result).to_str().unwrap();
            assert!(json_str.contains("User"));
            assert!(json_str.contains("email"));

            chameleon_free_string(result);
        }
    }

    #[test]
    fn test_parse_error_handling() {
        let input = CString::new("invalid syntax!!!").unwrap();
        let mut error: *mut c_char = ptr::null_mut();

        unsafe {
            let result = chameleon_parse_schema(input.as_ptr(), &mut error);

            assert!(result.is_null(), "Parse should fail");
            assert!(!error.is_null(), "Error should be set");

            let error_msg = CStr::from_ptr(error).to_str().unwrap();
            assert!(error_msg.contains("kind") || error_msg.contains("message"));

            chameleon_free_string(error);
        }
    }

    #[test]
    fn test_validate_schema_success() {
        let input = CString::new(
            r#"
            entity User {
                id: uuid primary,
                email: string,
            }
        "#,
        )
        .unwrap();

        let mut error: *mut c_char = ptr::null_mut();

        unsafe {
            let result = chameleon_validate_schema(input.as_ptr(), &mut error);

            assert_eq!(result, ChameleonResult::Ok, "Validation should succeed");

            if !error.is_null() {
                let json_str = CStr::from_ptr(error).to_str().unwrap();
                assert!(json_str.contains("\"valid\":true"));
                chameleon_free_string(error);
            }
        }
    }

    #[test]
    fn test_validate_schema_with_duplicates() {
        let input = CString::new(
            r#"
            entity User {
                id: uuid primary,
                email: string,
            }
            entity User {
                id: uuid primary,
                name: string,
            }
        "#,
        )
        .unwrap();

        let mut error: *mut c_char = ptr::null_mut();

        unsafe {
            let result = chameleon_validate_schema(input.as_ptr(), &mut error);

            assert_eq!(
                result,
                ChameleonResult::ValidationError,
                "Should detect duplicate"
            );
            assert!(!error.is_null(), "Error message should be set");

            let json_str = CStr::from_ptr(error).to_str().unwrap();
            assert!(json_str.contains("\"valid\":false"));
            assert!(json_str.contains("Duplicate entity"));

            chameleon_free_string(error);
        }
    }

    #[test]
    fn test_version() {
        unsafe {
            let version = CStr::from_ptr(chameleon_version());
            let version_str = version.to_str().unwrap();
            assert_eq!(version_str, env!("CARGO_PKG_VERSION"));
        }
    }

    #[test]
    fn test_free_null_is_safe() {
        unsafe {
            chameleon_free_string(ptr::null_mut());
        }
    }
    /// Take a JSON result returned by the cache/mutation functions.
    unsafe fn take_json(p: *const c_char) -> Value {
        assert!(!p.is_null(), "result must never be NULL");
        let text = CStr::from_ptr(p).to_str().unwrap().to_owned();
        chameleon_free_string(p as *mut c_char);
        serde_json::from_str(&text).expect("result is JSON")
    }

    #[test]
    fn test_set_schema_cache_rejects_bad_input() {
        let bad_utf8: &[u8] = &[b'{', 0xff, 0xfe, 0];
        let malformed = CString::new("{not json").unwrap();
        unsafe {
            for p in [
                ptr::null(),
                bad_utf8.as_ptr() as *const c_char,
                malformed.as_ptr(),
            ] {
                let v = take_json(set_schema_cache(p));
                assert_eq!(v["valid"], false);
                assert!(v["error"].as_str().is_some());
            }
        }
    }

    #[test]
    fn test_generate_mutation_sql_rejects_bad_input() {
        let bad_utf8: &[u8] = &[b'{', 0xff, 0xfe, 0];
        let malformed = CString::new("{not json").unwrap();
        let empty_obj = CString::new("{}").unwrap();
        unsafe {
            // NULL mutation, invalid UTF-8, malformed JSON
            for p in [
                ptr::null(),
                bad_utf8.as_ptr() as *const c_char,
                malformed.as_ptr(),
            ] {
                let v = take_json(generate_mutation_sql(p, empty_obj.as_ptr()));
                assert_eq!(v["valid"], false);
            }
            // Malformed and invalid-UTF-8 schema
            for p in [bad_utf8.as_ptr() as *const c_char, malformed.as_ptr()] {
                let v = take_json(generate_mutation_sql(empty_obj.as_ptr(), p));
                assert_eq!(v["valid"], false);
            }
        }
    }

    #[test]
    fn test_generate_sql_rejects_bad_input_and_null_error_out() {
        let ok = CString::new("{}").unwrap();
        let malformed = CString::new("{not json").unwrap();
        let bad_utf8: &[u8] = &[b'{', 0xff, 0xfe, 0];
        unsafe {
            // NULL error_out never crashes, whatever the input.
            assert_eq!(
                chameleon_generate_sql(ptr::null(), ok.as_ptr(), ptr::null_mut()),
                ChameleonResult::InternalError
            );
            assert_eq!(
                chameleon_generate_sql(malformed.as_ptr(), ok.as_ptr(), ptr::null_mut()),
                ChameleonResult::InternalError
            );
            let mut err: *mut c_char = ptr::null_mut();
            assert_eq!(
                chameleon_generate_sql(bad_utf8.as_ptr() as *const c_char, ok.as_ptr(), &mut err),
                ChameleonResult::InternalError
            );
            assert!(!err.is_null());
            chameleon_free_string(err);
        }
    }

    #[test]
    fn test_lock_cache_recovers_from_poisoning() {
        let _ = std::thread::spawn(|| {
            let _guard = CACHED_SCHEMA.lock().unwrap();
            panic!("poison the cache lock");
        })
        .join();
        assert!(CACHED_SCHEMA.is_poisoned());
        // A poisoned lock must not turn into a panic across the ABI.
        drop(lock_cache());
        let v = unsafe { take_json(clear_schema_cache()) };
        assert_eq!(v["valid"], true);
    }
}
