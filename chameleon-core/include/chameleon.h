#ifndef CHAMELEON_H
#define CHAMELEON_H

#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>

/**
 * Result code for FFI functions
 */
typedef enum ChameleonResult {
  Ok = 0,
  ParseError = 1,
  ValidationError = 2,
  InternalError = 3,
} ChameleonResult;

/**
 * Parse a schema from a string and return JSON representation
 *
 * # Safety
 * - `input` must be a valid null-terminated C string
 * - Caller must free the returned string with `chameleon_free_string`
 * - Returns NULL on error, check `error_out` for details
 */
char *chameleon_parse_schema(const char *input, char **error_out);

/**
 * Validate a schema (checks relations, constraints, etc.)
 * Returns JSON with structured errors
 *
 * # Safety
 *
 * - `input` must be null or point to a NUL-terminated string that stays valid
 *   for the whole call. It is only read. A null pointer or invalid UTF-8 gives
 *   `InternalError`.
 * - `error_out` must be null or point to a writable `*mut c_char`. The result
 *   (a JSON document) is returned through it, so a null `error_out` gives
 *   `InternalError`. On `Ok`, `ValidationError`, `ParseError` and on most
 *   errors the pointer is set to a string owned by this library; the caller
 *   must release it with [`chameleon_free_string`] exactly once.
 */
enum ChameleonResult chameleon_validate_schema(const char *input, char **error_out);

/**
 * Free a string allocated by Rust
 *
 * # Safety
 *
 * `s` must be null or a pointer previously returned by this library through an
 * output parameter (for example `error_out`), and it must not have been freed
 * before. After the call the pointer is dangling and must not be used. Pointers
 * not allocated by this library (or freed twice) are undefined behaviour.
 */
void chameleon_free_string(char *s);

/**
 * Get the version of the library
 */
const char *chameleon_version(void);

/**
 * Generate SQL from a query JSON + schema JSON
 *
 * # Safety
 *
 * - `query_json` and `schema_json` must be null or point to NUL-terminated
 *   strings that stay valid for the whole call. They are only read. A null
 *   pointer, invalid UTF-8 or malformed JSON gives `InternalError`.
 * - `error_out` must be null or point to a writable `*mut c_char`. The generated
 *   SQL is returned through it, so a null `error_out` gives `InternalError`. When
 *   the pointer is set, the string is owned by this library and the caller must
 *   release it with [`chameleon_free_string`] exactly once.
 */
enum ChameleonResult chameleon_generate_sql(const char *query_json,
                                            const char *schema_json,
                                            char **error_out);

/**
 * Generate migration SQL from a schema JSON
 *
 * # Safety
 *
 * - `schema_json` must be null or point to a NUL-terminated string that stays
 *   valid for the whole call. It is only read. A null pointer, invalid UTF-8 or
 *   malformed JSON gives `InternalError`.
 * - `error_out` must be null or point to a writable `*mut c_char`. The migration
 *   SQL is returned through it, so a null `error_out` gives `InternalError`. When
 *   the pointer is set, the string is owned by this library and the caller must
 *   release it with [`chameleon_free_string`] exactly once.
 */
enum ChameleonResult chameleon_generate_migration(const char *schema_json, char **error_out);

/**
 * Set schema cache for efficient batch operations
 *
 * Call this once before batch mutations, then pass NULL for schema_json
 * in generate_mutation_sql calls to reuse the cached schema
 *
 * # Safety
 * - `schema_json` must be NULL or a valid NUL-terminated C string.
 * - Never returns NULL for valid memory; the result is JSON
 *   `{"valid":true}` or `{"valid":false,"error":"..."}`. Free it with
 *   `chameleon_free_string`.
 */
const char *set_schema_cache(const char *schema_json);

/**
 * Clear the schema cache
 * Call this after batch operations to free memory
 */
const char *clear_schema_cache(void);

/**
 * Generate SQL for a mutation operation
 *
 * # Arguments
 * * `mutation_json` - Mutation spec: {"type":"insert|update|delete","entity":"Entity","fields":{...},"filters":{...}}
 * * `schema_json` - Schema JSON (pass NULL to use cached schema from set_schema_cache)
 *
 * # Returns
 * JSON: {"valid":true,"sql":"...","params":[...]} or {"valid":false,"error":"..."}
 *
 * # Safety
 * - `mutation_json` must be a valid NUL-terminated C string; NULL or invalid
 *   UTF-8 returns `{"valid":false,...}`.
 * - `schema_json` must be NULL or a valid NUL-terminated C string.
 * - Free the result with `chameleon_free_string`.
 */
const char *generate_mutation_sql(const char *mutation_json,
                                  const char *schema_json);

/**
 * Resolve physical names and ordered key columns for a parsed schema.
 *
 * # Safety
 * Same contract as chameleon_entity_to_table.
 */
char *chameleon_runtime_schema(const char *input, char **error_out);

/**
 * Render one physical identifier, preserving case (ADR-0017).
 *
 * # Safety
 * Same contract as chameleon_entity_to_table.
 */
char *chameleon_quote_ident(const char *input, char **error_out);

/**
 * Resolve the exact naming policy without applying pluralization.
 *
 * # Safety
 * Same contract as chameleon_entity_to_table.
 */
char *chameleon_exact_table(const char *input, char **error_out);

/**
 * Compare a DSL declaration with a catalog projection, ignoring logical names.
 *
 * # Safety
 * Same contract as chameleon_entity_to_table.
 */
char *chameleon_diff_observed(const char *input, char **error_out);

/**
 * Table name of an entity, under the one naming rule (`sql::naming`,
 * E1-17): `OrderItem` -> `order_items`, `Person` -> `people`.
 *
 * The result is not validated as an identifier; callers quote it with
 * their identifier check before it reaches SQL.
 *
 * # Safety
 * - `entity_name` must be NULL or a valid NUL-terminated C string.
 * - `error_out` may be NULL. When not NULL, it is set to NULL on success and
 *   to an error message on failure.
 * - Returns NULL on error (NULL input, invalid UTF-8). Free a non-NULL
 *   result and any error message with `chameleon_free_string`.
 */
char *chameleon_entity_to_table(const char *entity_name, char **error_out);

/**
 * Suggested entity name for an existing table, the best-effort inverse of
 * `chameleon_entity_to_table` (`order_items` -> `OrderItem`). Used by
 * introspection.
 *
 * # Safety
 * Same contract as `chameleon_entity_to_table`.
 */
char *chameleon_table_to_entity(const char *table_name, char **error_out);

/**
 * Canonical digest of a schema, `chm2:sha256:<64 hex>` (ADR-0005): the
 * identity of what the schema means, independent of formatting, comments
 * and declaration order. `source` is `.cham` text; it is parsed, type-checked
 * and canonicalized.
 *
 * A digest identifies content. It is not a signature: whoever can rewrite a
 * schema can also recompute its digest.
 *
 * # Safety
 * - `source` must be NULL or a valid NUL-terminated C string.
 * - `error_out` may be NULL. When not NULL, it is set to NULL on success and
 *   to an error message on failure (NULL input, invalid UTF-8, or a schema
 *   that does not parse, does not type-check or has no canonical form).
 * - Returns NULL on error. Free a non-NULL result and any error message with
 *   `chameleon_free_string`.
 */
char *chameleon_schema_digest(const char *source, char **error_out);

#endif  /* CHAMELEON_H */
