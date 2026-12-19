use super::naming::quote_ident;
use crate::ast::{BelongsToKeyError, Entity, Relation, RelationKind, Schema};
use crate::canonical::vocabulary::{column_name, table_name};
use crate::query::{
    ComparisonOp, FieldPath, FilterCondition, FilterExpr, FilterValue, LogicalOp, OrderByClause,
    Query, SortDirection,
};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

/// Character used to escape LIKE wildcards in user values.
const LIKE_ESCAPE: char = '\\';

/// A value bound to a placeholder (`$1`, `$2`, ...) of a generated statement.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum SqlParam {
    String(String),
    Int(i64),
    Float(f64),
    Bool(bool),
    Null,
    /// The ids of the parent rows, supplied by the executor at run time
    /// (bound as an array, used with `= ANY($n)`).
    ParentIds,
}

/// Result of generating SQL for a query
/// A single logical query can produce multiple SQL statements
/// (main query + eager loading queries)
///
/// Statement text only contains placeholders; values travel in the
/// parameter lists. The parameter lists default to empty so that older
/// consumers of the JSON keep deserializing.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct GeneratedSQL {
    /// The main SELECT query
    pub main_query: String,
    /// Includes may require extra parent fields hidden from the projection.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub execution_query: Option<String>,
    /// Eager loading queries (one per include level)
    /// Each tuple is (relation_name, sql)
    pub eager_queries: Vec<(String, String)>,
    /// Parameters of the main query, in placeholder order
    #[serde(default)]
    pub main_params: Vec<SqlParam>,
    /// Parameters of each eager query, parallel to `eager_queries`
    #[serde(default)]
    pub eager_params: Vec<Vec<SqlParam>>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub eager_batches: Vec<EagerBatch>,
}

/// The executor appends only numbered placeholders to this prefix.
/// Physical identifiers never need to be parsed or rewritten.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct EagerBatch {
    pub target: String,
    pub fields: Vec<String>,
    pub prefix: String,
}

/// Collects parameters while a statement is built.
#[derive(Default)]
struct Params(Vec<SqlParam>);

impl Params {
    /// Register a value and return its placeholder.
    fn push(&mut self, value: SqlParam) -> String {
        self.0.push(value);
        format!("${}", self.0.len())
    }
}

/// Generate SQL from a Query + Schema
pub fn generate_sql(query: &Query, schema: &Schema) -> Result<GeneratedSQL, SqlGenError> {
    let entity = schema
        .get_entity(&query.entity)
        .ok_or_else(|| SqlGenError::UnknownEntity(query.entity.clone()))?;

    // Validate every identifier before any SQL is produced.
    validate_query(query, entity, schema)?;

    let eager = build_eager_queries(&query.entity, &query.includes, schema)?;
    let mut params = Params::default();
    let main_query = build_main_query(query, entity, schema, &mut params)?;
    let mut expanded = query.clone();
    if !query.select_fields.is_empty() {
        for ((path, _), batch) in eager.queries.iter().zip(&eager.batches) {
            if !path.contains('.') {
                for field in &batch.fields {
                    if !expanded.select_fields.contains(field) {
                        expanded.select_fields.push(field.clone());
                    }
                }
            }
        }
    }
    let execution_query = if expanded.select_fields != query.select_fields {
        Some(build_main_query(
            &expanded,
            entity,
            schema,
            &mut Params::default(),
        )?)
    } else {
        None
    };

    Ok(GeneratedSQL {
        main_query,
        execution_query,
        eager_queries: eager.queries,
        main_params: params.0,
        eager_params: eager.params,
        eager_batches: eager.batches,
    })
}

// ─── VALIDATION ───

fn table_for(schema: &Schema, entity: &Entity) -> Result<String, SqlGenError> {
    quote(&table_name(entity, schema.naming))
}

fn column_for(entity: &Entity, name: &str) -> Result<String, SqlGenError> {
    require_field(entity, name)?;
    quote(&column_name(entity, name))
}

fn quote(name: &str) -> Result<String, SqlGenError> {
    quote_ident(name).ok_or_else(|| SqlGenError::InvalidIdentifier(name.to_string()))
}

fn require_field<'a>(
    entity: &'a Entity,
    field: &str,
) -> Result<&'a crate::ast::Field, SqlGenError> {
    entity
        .fields
        .get(field)
        .ok_or_else(|| SqlGenError::UnknownField {
            entity: entity.name.clone(),
            field: field.to_string(),
        })
}

fn require_relation<'a>(
    entity: &'a Entity,
    relation: &str,
) -> Result<&'a crate::ast::Relation, SqlGenError> {
    entity
        .relations
        .get(relation)
        .ok_or_else(|| SqlGenError::UnknownRelation {
            entity: entity.name.clone(),
            relation: relation.to_string(),
        })
}

fn require_entity<'a>(schema: &'a Schema, name: &str) -> Result<&'a Entity, SqlGenError> {
    schema
        .get_entity(name)
        .ok_or_else(|| SqlGenError::UnknownEntity(name.to_string()))
}

/// Validate a filter path against the schema.
/// Supported shapes: `field` and `relation.field`.
fn validate_field_path(
    path: &FieldPath,
    entity: &Entity,
    schema: &Schema,
) -> Result<(), SqlGenError> {
    let rendered = path.segments.join(".");
    match path.segments.as_slice() {
        [field] => {
            require_field(entity, field)?;
            Ok(())
        }
        [relation, field] => {
            let rel = require_relation(entity, relation)?;
            let target = require_entity(schema, &rel.target_entity)?;
            require_field(target, field)?;
            Ok(())
        }
        [] => Err(SqlGenError::InvalidPath(rendered)),
        _ => {
            // Every segment must still exist; the depth is what is unsupported.
            let mut current = entity;
            for relation in &path.segments[..path.segments.len() - 1] {
                let rel = require_relation(current, relation)?;
                current = require_entity(schema, &rel.target_entity)?;
            }
            require_field(current, &path.segments[path.segments.len() - 1])?;
            Err(SqlGenError::UnsupportedPath(rendered))
        }
    }
}

fn validate_include(path: &[String], entity: &Entity, schema: &Schema) -> Result<(), SqlGenError> {
    if path.is_empty() {
        return Err(SqlGenError::InvalidPath(String::new()));
    }
    let mut current = entity;
    for relation in path {
        let rel = require_relation(current, relation)?;
        current = require_entity(schema, &rel.target_entity)?;
    }
    Ok(())
}

fn validate_filter(expr: &FilterExpr, entity: &Entity, schema: &Schema) -> Result<(), SqlGenError> {
    match expr {
        FilterExpr::Condition(cond) => validate_field_path(&cond.field, entity, schema),
        FilterExpr::Binary { left, right, .. } => {
            validate_filter(left, entity, schema)?;
            validate_filter(right, entity, schema)
        }
    }
}

fn validate_query(query: &Query, entity: &Entity, schema: &Schema) -> Result<(), SqlGenError> {
    for field in &query.select_fields {
        require_field(entity, field)?;
    }
    for filter in &query.filters {
        validate_filter(filter, entity, schema)?;
    }
    for clause in &query.order_by {
        require_field(entity, &clause.field)?;
    }
    for include in &query.includes {
        validate_include(&include.path, entity, schema)?;
    }
    Ok(())
}

// ─── MAIN QUERY ───

/// Extract filters that target relations (e.g., "orders.total")
fn extract_join_filters(query: &Query) -> Vec<&FilterExpr> {
    query
        .filters
        .iter()
        .filter(|f| filter_expr_is_nested(f))
        .collect()
}

/// Check if a filter expression references a nested path
fn filter_expr_is_nested(expr: &FilterExpr) -> bool {
    match expr {
        FilterExpr::Condition(cond) => cond.field.is_nested(),
        FilterExpr::Binary { left, right, .. } => {
            filter_expr_is_nested(left) || filter_expr_is_nested(right)
        }
    }
}

/// Build the main SELECT query
fn build_main_query(
    query: &Query,
    entity: &Entity,
    schema: &Schema,
    params: &mut Params,
) -> Result<String, SqlGenError> {
    let table_name = table_for(schema, entity)?;
    let join_filters = extract_join_filters(query);
    let joins = build_joins(entity, &join_filters, schema)?;
    let needs_join = !joins.targets.is_empty();

    let mut parts: Vec<String> = Vec::new();

    // SELECT
    let columns = build_select_columns(&table_name, entity, needs_join, &query.select_fields)?;
    let distinct = if needs_join { "DISTINCT " } else { "" };
    parts.push(format!("SELECT {}{}", distinct, columns));

    // FROM
    parts.push(format!("FROM {}", table_name));

    // JOINs (for relation filters)
    if needs_join {
        parts.push(joins.clauses.join("\n"));
    }

    // WHERE
    let where_clause = build_where(&query.filters, &table_name, &joins, entity, params)?;
    if !where_clause.is_empty() {
        parts.push(format!("WHERE {}", where_clause));
    }

    // ORDER BY
    if !query.order_by.is_empty() {
        parts.push(build_order_by(
            &query.order_by,
            &table_name,
            needs_join,
            entity,
        )?);
    }

    // LIMIT
    if let Some(limit) = query.limit {
        parts.push(format!("LIMIT {}", limit));
    }

    // OFFSET
    if let Some(offset) = query.offset {
        parts.push(format!("OFFSET {}", offset));
    }

    Ok(parts.join("\n"))
}

/// Build SELECT column list
/// If select_fields is empty, select all fields (SELECT *)
/// Otherwise, select only specified fields
fn build_select_columns(
    table_name: &str,
    entity: &Entity,
    qualify: bool,
    select_fields: &[String],
) -> Result<String, SqlGenError> {
    let names: Vec<&String> = if select_fields.is_empty() {
        entity
            .sorted_fields()
            .into_iter()
            .map(|f| &f.name)
            .collect()
    } else {
        select_fields.iter().collect()
    };

    let columns = names
        .into_iter()
        .map(|name| {
            let column = column_for(entity, name)?;
            Ok(if qualify {
                format!("{}.{}", table_name, column)
            } else {
                column
            })
        })
        .collect::<Result<Vec<String>, SqlGenError>>()?;

    Ok(columns.join(", "))
}

#[derive(Default)]
struct Joins<'a> {
    clauses: Vec<String>,
    targets: BTreeMap<String, (&'a Entity, String)>,
}

fn build_joins<'a>(
    entity: &Entity,
    filters: &[&FilterExpr],
    schema: &'a Schema,
) -> Result<Joins<'a>, SqlGenError> {
    let mut joins = Joins::default();
    let source = table_for(schema, entity)?;
    let mut used = BTreeSet::from([source.clone()]);
    let mut names = Vec::new();
    for filter in filters {
        collect_join_relations(filter, &mut names);
    }
    names.sort();
    names.dedup();
    for name in names {
        let relation = require_relation(entity, &name)?;
        let target = require_entity(schema, &relation.target_entity)?;
        let table = table_for(schema, target)?;
        // A self-join or a second path to the same table needs its own qualifier.
        let mut qualifier = table.clone();
        let mut index = joins.targets.len();
        while !used.insert(qualifier.clone()) {
            qualifier = quote(&format!("chm_join_{index}"))?;
            index += 1;
        }
        let from = if table == qualifier {
            table
        } else {
            format!("{table} AS {qualifier}")
        };
        let (local, remote, _) = relation_columns(schema, entity, target, relation)?;
        let on = local
            .iter()
            .zip(remote)
            .map(|(l, r)| format!("{qualifier}.{r} = {source}.{l}"))
            .collect::<Vec<_>>()
            .join(" AND ");
        joins.clauses.push(format!("INNER JOIN {from} ON {on}"));
        joins.targets.insert(name, (target, qualifier));
    }
    Ok(joins)
}

/// Collect relation names from nested filter expressions
fn collect_join_relations(expr: &FilterExpr, relations: &mut Vec<String>) {
    match expr {
        FilterExpr::Condition(cond) => {
            if cond.field.is_nested() {
                relations.push(cond.field.root().to_string());
            }
        }
        FilterExpr::Binary { left, right, .. } => {
            collect_join_relations(left, relations);
            collect_join_relations(right, relations);
        }
    }
}

/// Build WHERE clause
fn build_where(
    filters: &[FilterExpr],
    table_name: &str,
    joins: &Joins<'_>,
    entity: &Entity,
    params: &mut Params,
) -> Result<String, SqlGenError> {
    let conditions: Vec<String> = filters
        .iter()
        .map(|f| filter_expr_to_sql(f, table_name, joins, entity, params))
        .collect::<Result<Vec<_>, _>>()?;

    Ok(conditions.join(" AND "))
}

/// Convert a FilterExpr to SQL
fn filter_expr_to_sql(
    expr: &FilterExpr,
    table_name: &str,
    joins: &Joins<'_>,
    entity: &Entity,
    params: &mut Params,
) -> Result<String, SqlGenError> {
    match expr {
        FilterExpr::Condition(cond) => condition_to_sql(cond, table_name, joins, entity, params),
        FilterExpr::Binary { left, op, right } => {
            let left_sql = filter_expr_to_sql(left, table_name, joins, entity, params)?;
            let right_sql = filter_expr_to_sql(right, table_name, joins, entity, params)?;
            let op_sql = match op {
                LogicalOp::And => "AND",
                LogicalOp::Or => "OR",
            };
            Ok(format!("({} {} {})", left_sql, op_sql, right_sql))
        }
    }
}

/// Convert a single condition to SQL
fn condition_to_sql(
    cond: &FilterCondition,
    table_name: &str,
    joins: &Joins<'_>,
    entity: &Entity,
    params: &mut Params,
) -> Result<String, SqlGenError> {
    let field_sql = match cond.field.segments.as_slice() {
        [relation, field] => {
            let (target, qualifier) =
                joins
                    .targets
                    .get(relation)
                    .ok_or_else(|| SqlGenError::UnknownRelation {
                        entity: entity.name.clone(),
                        relation: relation.clone(),
                    })?;
            format!("{}.{}", qualifier, column_for(target, field)?)
        }
        [field] if !joins.targets.is_empty() => {
            format!("{}.{}", table_name, column_for(entity, field)?)
        }
        [field] => column_for(entity, field)?,
        _ => return Err(SqlGenError::UnsupportedPath(cond.field.segments.join("."))),
    };

    let value = filter_value_to_param(&cond.value);

    match (&cond.op, &cond.value) {
        (ComparisonOp::Like, FilterValue::String(s)) => {
            let placeholder = params.push(SqlParam::String(like_pattern(s)));
            Ok(format!(
                "{} LIKE {} ESCAPE '{}'",
                field_sql, placeholder, LIKE_ESCAPE
            ))
        }
        (ComparisonOp::Like, _) => Err(SqlGenError::UnsupportedOperator("Like".to_string())),
        (ComparisonOp::In, _) => Err(SqlGenError::UnsupportedOperator("In".to_string())),
        (op, _) => {
            let op_str = match op {
                ComparisonOp::Eq => "=",
                ComparisonOp::Neq => "!=",
                ComparisonOp::Gt => ">",
                ComparisonOp::Gte => ">=",
                ComparisonOp::Lt => "<",
                ComparisonOp::Lte => "<=",
                ComparisonOp::Like | ComparisonOp::In => {
                    return Err(SqlGenError::UnsupportedOperator(format!("{:?}", op)))
                }
            };
            // Floats are bound as numeric so that comparing them with an
            // integer column keeps the exact value instead of being narrowed
            // to the column type.
            let cast = if matches!(value, SqlParam::Float(_)) {
                "::numeric"
            } else {
                ""
            };
            let placeholder = params.push(value);
            Ok(format!("{} {} {}{}", field_sql, op_str, placeholder, cast))
        }
    }
}

/// Convert a filter value into a bound parameter.
fn filter_value_to_param(value: &FilterValue) -> SqlParam {
    match value {
        FilterValue::String(s) => SqlParam::String(s.clone()),
        FilterValue::Int(n) => SqlParam::Int(*n),
        FilterValue::Float(f) => SqlParam::Float(*f),
        FilterValue::Bool(b) => SqlParam::Bool(*b),
        FilterValue::Null => SqlParam::Null,
    }
}

/// Build a "contains" pattern: wildcards and the escape character in the
/// value are escaped so they match literally.
pub(super) fn like_pattern(value: &str) -> String {
    let mut pattern = String::with_capacity(value.len() + 2);
    pattern.push('%');
    for ch in value.chars() {
        if ch == '%' || ch == '_' || ch == LIKE_ESCAPE {
            pattern.push(LIKE_ESCAPE);
        }
        pattern.push(ch);
    }
    pattern.push('%');
    pattern
}

/// Build ORDER BY clause
fn build_order_by(
    order_by: &[OrderByClause],
    table_name: &str,
    qualify: bool,
    entity: &Entity,
) -> Result<String, SqlGenError> {
    let clauses = order_by
        .iter()
        .map(|o| {
            let column = column_for(entity, &o.field)?;
            let field = if qualify {
                format!("{}.{}", table_name, column)
            } else {
                column
            };
            let dir = match o.direction {
                SortDirection::Asc => "ASC",
                SortDirection::Desc => "DESC",
            };
            Ok(format!("{} {}", field, dir))
        })
        .collect::<Result<Vec<String>, SqlGenError>>()?;

    Ok(format!("ORDER BY {}", clauses.join(", ")))
}

// ─── EAGER QUERIES ───

#[derive(Default)]
struct EagerQueries {
    queries: Vec<(String, String)>,
    params: Vec<Vec<SqlParam>>,
    batches: Vec<EagerBatch>,
    processed: BTreeSet<String>,
}

/// Build eager loading queries
fn build_eager_queries(
    root_entity: &str,
    includes: &[crate::query::IncludePath],
    schema: &Schema,
) -> Result<EagerQueries, SqlGenError> {
    let mut eager = EagerQueries::default();
    for include in includes {
        build_eager_query_for_path(root_entity, &include.path, "", schema, &mut eager)?;
    }

    Ok(eager)
}

/// Build a single eager loading query for a given path
fn build_eager_query_for_path(
    current_entity: &str,
    path: &[String],
    parent_path: &str,
    schema: &Schema,
    eager: &mut EagerQueries,
) -> Result<(), SqlGenError> {
    if path.is_empty() {
        return Ok(());
    }

    let rel_name = &path[0];
    let full_path = if parent_path.is_empty() {
        rel_name.clone()
    } else {
        format!("{}.{}", parent_path, rel_name)
    };

    let entity = require_entity(schema, current_entity)?;
    let relation = require_relation(entity, rel_name)?;

    // Skip if already processed, but continue processing deeper paths
    if eager.processed.insert(full_path.clone()) {
        let target_entity = require_entity(schema, &relation.target_entity)?;
        let target_table = table_for(schema, target_entity)?;
        let columns = build_select_columns(&target_table, target_entity, false, &[])?;
        let (local, remote, fields) = relation_columns(schema, entity, target_entity, relation)?;
        let lhs = if remote.len() == 1 {
            remote[0].clone()
        } else {
            format!("({})", remote.join(", "))
        };
        let select = format!("SELECT {columns}\nFROM {target_table}\nWHERE {lhs}");
        let prefix = format!("{select} IN (");
        // Preserve the single-key preview contract. Composite and keyless
        // parents expose one example tuple in relation order.
        let (sql, count) = if let [field] = entity.primary_fields().as_slice() {
            let pk = column_for(entity, field)?;
            let sql = if local.len() == 1 && local[0] == pk {
                format!("{select} = ANY($1)")
            } else {
                format!(
                    "{prefix}SELECT {} FROM {} WHERE {pk} = ANY($1))",
                    local.join(", "),
                    table_for(schema, entity)?
                )
            };
            (sql, 1)
        } else {
            let args = (1..=fields.len())
                .map(|n| format!("${}", n))
                .collect::<Vec<_>>()
                .join(", ");
            (format!("{prefix}({args}))"), fields.len())
        };
        eager.queries.push((full_path.clone(), sql));
        eager.params.push(vec![SqlParam::ParentIds; count]);
        eager.batches.push(EagerBatch {
            target: target_entity.name.clone(),
            fields,
            prefix,
        });
    }

    // Process deeper paths
    if path.len() > 1 {
        build_eager_query_for_path(
            &relation.target_entity,
            &path[1..],
            &full_path,
            schema,
            eager,
        )?;
    }

    Ok(())
}

type RelationColumns = (Vec<String>, Vec<String>, Vec<String>);
/// Return paired physical columns and the logical source fields in navigation order, for JOIN and Include.
fn relation_columns(
    schema: &Schema,
    entity: &Entity,
    target: &Entity,
    relation: &Relation,
) -> Result<RelationColumns, SqlGenError> {
    let key = schema.relation_key(entity, relation).map_err(|e| match e {
        BelongsToKeyError::Missing => SqlGenError::MissingForeignKey {
            entity: entity.name.clone(),
            relation: relation.name.clone(),
        },
        BelongsToKeyError::Ambiguous(candidates) => SqlGenError::AmbiguousForeignKey {
            entity: entity.name.clone(),
            relation: relation.name.clone(),
            candidates,
        },
    })?;
    let many = relation.kind == RelationKind::HasMany;
    let references = relation.referenced_fields(if many { entity } else { target });
    if key.is_empty() || key.len() != references.len() {
        return Err(SqlGenError::MissingForeignKey {
            entity: entity.name.clone(),
            relation: relation.name.clone(),
        });
    }
    let (local, remote) = if many {
        (references, key)
    } else {
        (key, references)
    };
    Ok((
        local
            .iter()
            .map(|s| column_for(entity, s))
            .collect::<Result<_, _>>()?,
        remote
            .iter()
            .map(|s| column_for(target, s))
            .collect::<Result<_, _>>()?,
        local,
    ))
}

/// Errors during SQL generation
#[derive(Debug, Clone, PartialEq)]
pub enum SqlGenError {
    UnknownEntity(String),
    UnknownRelation {
        entity: String,
        relation: String,
    },
    UnknownField {
        entity: String,
        field: String,
    },
    MissingForeignKey {
        entity: String,
        relation: String,
    },
    AmbiguousForeignKey {
        entity: String,
        relation: String,
        candidates: Vec<String>,
    },
    InvalidIdentifier(String),
    InvalidPath(String),
    UnsupportedPath(String),
    UnsupportedOperator(String),
}

impl std::fmt::Display for SqlGenError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            SqlGenError::UnknownEntity(name) => write!(f, "Unknown entity: {}", name),
            SqlGenError::UnknownRelation { entity, relation } => {
                write!(f, "Unknown relation '{}' in entity '{}'", relation, entity)
            }
            SqlGenError::UnknownField { entity, field } => {
                write!(f, "Unknown field '{}' in entity '{}'", field, entity)
            }
            SqlGenError::MissingForeignKey { entity, relation } => write!(
                f,
                "Missing foreign key for relation '{}' in '{}'",
                relation, entity
            ),
            SqlGenError::AmbiguousForeignKey {
                entity,
                relation,
                candidates,
            } => write!(
                f,
                "Ambiguous foreign key for relation '{}' in '{}' ({}): name the field '{}_id'",
                relation,
                entity,
                candidates.join(", "),
                relation
            ),
            SqlGenError::InvalidIdentifier(_) => write!(f, "Invalid identifier"),
            SqlGenError::InvalidPath(path) => write!(f, "Invalid field path '{}'", path),
            SqlGenError::UnsupportedPath(path) => write!(
                f,
                "Unsupported field path '{}': only 'field' and 'relation.field' are supported",
                path
            ),
            SqlGenError::UnsupportedOperator(op) => {
                write!(f, "Operator '{}' is not supported for this value", op)
            }
        }
    }
}
