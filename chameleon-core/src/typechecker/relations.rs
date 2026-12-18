use super::errors::TypeCheckError;
use crate::ast::{Action, BelongsToKeyError, Entity, Relation, RelationKind, Schema};
use std::collections::BTreeSet;

pub fn check_relations(schema: &Schema) -> Vec<TypeCheckError> {
    let mut errors = Vec::new();
    for entity in &schema.entities {
        for relation in entity.sorted_relations() {
            if let Err(err) = check_relation(schema, entity, relation) {
                errors.push(*err);
            }
        }
    }
    errors
}

fn check_relation(
    schema: &Schema,
    entity: &Entity,
    relation: &Relation,
) -> Result<(), Box<TypeCheckError>> {
    let target = schema.get_entity(&relation.target_entity).ok_or_else(|| {
        TypeCheckError::UnknownRelationTarget {
            entity: entity.name.clone(),
            relation: relation.name.clone(),
            target: relation.target_entity.clone(),
        }
    })?;
    let (parent, child) = match relation.kind {
        RelationKind::HasMany => (entity, target),
        RelationKind::BelongsTo => (target, entity),
        _ => return Ok(()),
    };
    let many = relation.kind == RelationKind::HasMany;
    let invalid = |reason: String| {
        if many {
            TypeCheckError::InvalidDeclaration {
                path: format!("{}.{}", entity.name, relation.name),
                reason,
            }
        } else {
            TypeCheckError::InvalidBelongsTo {
                entity: entity.name.clone(),
                relation: relation.name.clone(),
                reason,
            }
        }
    };
    let key = schema
        .relation_key(entity, relation)
        .map_err(|error| match error {
            BelongsToKeyError::Missing if many => TypeCheckError::MissingForeignKey {
                entity: entity.name.clone(),
                relation: relation.name.clone(),
            },
            BelongsToKeyError::Missing => invalid(format!(
                "no foreign key found; use 'via' or a field named '{}_id'",
                relation.name
            )),
            BelongsToKeyError::Ambiguous(candidates) => invalid(format!(
                "foreign key is ambiguous ({}); specify 'via'",
                candidates.join(", ")
            )),
        })?;
    let referenced = relation.referenced_fields(parent);
    if key.len() != referenced.len() {
        return Err(invalid(format!(
            "{} key fields but {} referenced fields on '{}'",
            key.len(),
            referenced.len(),
            parent.name
        ))
        .into());
    }
    if key.iter().collect::<BTreeSet<_>>().len() != key.len() {
        return Err(invalid(format!(
            "duplicate foreign key field in '{}.({})'",
            child.name,
            key.join(", ")
        ))
        .into());
    }
    let actions = [relation.options.on_delete, relation.options.on_update];
    for (local, remote) in key.iter().zip(&referenced) {
        let field = child.fields.get(local).ok_or_else(|| {
            if many {
                TypeCheckError::InvalidForeignKey {
                    entity: entity.name.clone(),
                    relation: relation.name.clone(),
                    target: target.name.clone(),
                    foreign_key: local.clone(),
                }
            } else {
                invalid(format!("'{}' has no field '{}'", child.name, local))
            }
        })?;
        let owner = parent.fields.get(remote).ok_or_else(|| {
            invalid(format!(
                "unknown referenced field '{}.{}'",
                parent.name, remote
            ))
        })?;
        if field.field_type != owner.field_type {
            if many {
                return Err(TypeCheckError::ForeignKeyTypeMismatch {
                    entity: entity.name.clone(),
                    relation: relation.name.clone(),
                    target: target.name.clone(),
                    foreign_key: local.clone(),
                    fk_type: format!("{:?}", field.field_type),
                    pk: remote.clone(),
                    pk_type: format!("{:?}", owner.field_type),
                }
                .into());
            }
            return Err(invalid(format!(
                "foreign key '{}.{}' has type {:?}, but '{}.{}' has type {:?}",
                child.name, local, field.field_type, parent.name, remote, owner.field_type
            ))
            .into());
        }
        if !field.nullable && actions.contains(&Some(Action::SetNull)) {
            return Err(invalid(format!(
                "SET NULL requires nullable field '{}.{}'",
                child.name, local
            ))
            .into());
        }
        if !field.nullable && field.default.is_none() && actions.contains(&Some(Action::SetDefault))
        {
            return Err(invalid(format!(
                "SET DEFAULT requires a default for non-nullable field '{}.{}'",
                child.name, local
            ))
            .into());
        }
    }
    let unique = parent.storage.unique.contains(&referenced)
        || matches!(referenced.as_slice(),[name] if parent.fields.get(name).is_some_and(|f|f.unique));
    if !unique && referenced != parent.primary_fields() {
        return Err(invalid(format!(
            "'{}.({})' must be a primary or unique key",
            parent.name,
            referenced.join(", ")
        ))
        .into());
    }
    Ok(())
}

/// Preserve the previous check only for legacy, non-DSL relation kinds.
pub fn check_circular_dependencies(schema: &Schema) -> Vec<TypeCheckError> {
    let mut errors = Vec::new();
    let mut visited: Vec<String> = Vec::new();
    let mut in_stack: Vec<String> = Vec::new();

    for entity in &schema.entities {
        if !visited.contains(&entity.name) {
            if let Some(cycle) = dfs(schema, &entity.name, &mut visited, &mut in_stack) {
                errors.push(TypeCheckError::CircularDependency { cycle });
            }
        }
    }

    errors
}

fn dfs(
    schema: &Schema,
    current: &str,
    visited: &mut Vec<String>,
    in_stack: &mut Vec<String>,
) -> Option<Vec<String>> {
    visited.push(current.to_string());
    in_stack.push(current.to_string());

    if let Some(entity) = schema.get_entity(current) {
        for relation in entity.sorted_relations() {
            if matches!(
                relation.kind,
                RelationKind::HasMany | RelationKind::BelongsTo
            ) {
                continue;
            }

            let target = &relation.target_entity;

            // A self-reference (e.g. Category.children) is a tree, not a cycle
            if target == current {
                continue;
            }

            if !visited.contains(target) {
                if let Some(cycle) = dfs(schema, target, visited, in_stack) {
                    return Some(cycle);
                }
            } else if in_stack.contains(target) {
                let start = in_stack.iter().position(|n| n == target).unwrap();
                let mut cycle: Vec<String> = in_stack[start..].to_vec();
                cycle.push(target.clone());
                return Some(cycle);
            }
        }
    }

    in_stack.pop();
    None
}
