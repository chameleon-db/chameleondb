use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, HashMap};

/// Serializes a map with its keys in order. The maps are HashMaps, whose
/// iteration order changes from one run to the next; the schema JSON that
/// crosses the FFI boundary must not.
fn ordered_map<S, V>(map: &HashMap<String, V>, serializer: S) -> Result<S::Ok, S::Error>
where
    S: serde::Serializer,
    V: Serialize,
{
    map.iter().collect::<BTreeMap<_, _>>().serialize(serializer)
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Action {
    Cascade,
    Restrict,
    #[serde(rename = "set null")]
    SetNull,
    #[serde(rename = "set default")]
    SetDefault,
    #[serde(rename = "no action")]
    NoAction,
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Naming {
    #[default]
    Plural,
    Exact,
}

impl Naming {
    fn is_plural(&self) -> bool {
        *self == Self::Plural
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Schema {
    #[serde(default, skip_serializing_if = "Naming::is_plural")]
    pub naming: Naming,
    pub entities: Vec<Entity>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Entity {
    #[serde(default, skip_serializing_if = "StorageDeclaration::is_empty")]
    pub storage: StorageDeclaration,
    /// Byte offsets in the input, excluded from the wire representation.
    #[serde(skip)]
    pub offsets: BTreeMap<String, usize>,
    pub name: String,
    #[serde(serialize_with = "ordered_map")]
    pub fields: HashMap<String, Field>,
    #[serde(serialize_with = "ordered_map")]
    pub relations: HashMap<String, Relation>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Field {
    pub name: String,
    pub field_type: FieldType,
    pub nullable: bool,
    pub unique: bool,
    pub primary_key: bool,
    pub default: Option<DefaultValue>,
    pub backend: Option<BackendAnnotation>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum FieldType {
    UUID,
    String,
    Int,
    Decimal,
    Bool,
    Timestamp,
    Float,
    Date,
    Json,
    Vector(usize),
    Array(Box<FieldType>),
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum DefaultValue {
    Now,
    UUIDv4,
    StringLiteral(String),
    BoolLiteral(bool),
    IntLiteral(i64),
    FloatLiteral(f64),
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Relation {
    #[serde(default, skip_serializing_if = "RelationOptions::is_empty")]
    pub options: RelationOptions,
    pub name: String,
    pub kind: RelationKind,
    pub target_entity: String,
    pub foreign_key: Option<String>,
    pub through: Option<String>, // para many_to_many
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum RelationKind {
    HasOne,
    HasMany,
    BelongsTo,
    ManyToMany,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct StorageDeclaration {
    pub table: Option<String>,
    pub columns: BTreeMap<String, String>,
    pub primary: Vec<String>,
    pub unique: Vec<Vec<String>>,
}

impl StorageDeclaration {
    fn is_empty(&self) -> bool {
        self == &Self::default()
    }
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct RelationOptions {
    /// Single-column keys use the existing foreign_key member.
    pub composite: Vec<String>,
    pub references: Vec<String>,
    pub on_delete: Option<Action>,
    pub on_update: Option<Action>,
}

impl RelationOptions {
    fn is_empty(&self) -> bool {
        self == &Self::default()
    }
}

// Helper types para el parser LALRPOP
#[derive(Debug)]
pub enum EntityItem {
    Field(Field, Option<String>),
    Primary(Vec<String>),
    Unique(Vec<String>),
    Relation(Relation),
}

#[derive(Debug)]
pub enum FieldModifier {
    Column(String),
    Primary,
    Unique,
    Nullable,
    Default(DefaultValue),
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub enum BackendAnnotation {
    OLTP,   // default, implícito
    Cache,  // @cache
    OLAP,   // @olap
    Vector, // @vector
    ML,     // @ml (futuro)
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct BackendCapabilities {
    pub name: String,
    pub annotation: BackendAnnotation,
    pub supports_transactions: bool,
    pub supports_relations: bool,
    pub fallback: Option<BackendAnnotation>, // ej: @cache fallback a OLTP
}

impl Default for Schema {
    fn default() -> Self {
        Self::new()
    }
}

impl Schema {
    pub fn new() -> Self {
        Schema {
            naming: Naming::Plural,
            entities: Vec::new(),
        }
    }

    pub fn add_entity(&mut self, entity: Entity) {
        self.entities.push(entity);
    }

    // Helper para búsquedas rápidas
    pub fn get_entity(&self, name: &str) -> Option<&Entity> {
        self.entities.iter().find(|e| e.name == name)
    }

    pub fn get_entity_mut(&mut self, name: &str) -> Option<&mut Entity> {
        self.entities.iter_mut().find(|e| e.name == name)
    }

    /// Column of `entity` that holds the key of a BelongsTo relation.
    ///
    /// The DSL has no `via` for BelongsTo, so the key is found, in order:
    /// 1. an explicit `foreign_key` on the relation;
    /// 2. the `via` of the has-many on the target that points back at `entity`
    ///    (`User.posts: [Post] via author_id` gives `Post.author` the key `author_id`);
    /// 3. a field named `<relation>_id` on `entity`.
    ///
    /// With several has-many relations pointing back, `<relation>_id` breaks the tie.
    pub fn belongs_to_key(
        &self,
        entity: &Entity,
        relation: &Relation,
    ) -> Result<String, BelongsToKeyError> {
        if let Some(fk) = &relation.foreign_key {
            return Ok(fk.clone());
        }

        let conventional = format!("{}_id", relation.name);
        let mut candidates: Vec<String> = self
            .get_entity(&relation.target_entity)
            .map(|target| {
                target
                    .relations
                    .values()
                    .filter(|r| r.kind == RelationKind::HasMany && r.target_entity == entity.name)
                    .filter_map(|r| r.foreign_key.clone())
                    .filter(|fk| entity.fields.contains_key(fk))
                    .collect()
            })
            .unwrap_or_default();
        candidates.sort();
        candidates.dedup();

        match candidates.len() {
            1 => Ok(candidates.remove(0)),
            0 if entity.fields.contains_key(&conventional) => Ok(conventional),
            0 => Err(BelongsToKeyError::Missing),
            _ if candidates.contains(&conventional) => Ok(conventional),
            _ => Err(BelongsToKeyError::Ambiguous(candidates)),
        }
    }
}

/// Why the key of a BelongsTo relation could not be resolved.
#[derive(Debug, Clone, PartialEq)]
pub enum BelongsToKeyError {
    Missing,
    Ambiguous(Vec<String>),
}

impl Entity {
    pub fn new(name: String) -> Self {
        Entity {
            storage: StorageDeclaration::default(),
            offsets: BTreeMap::new(),
            name,
            fields: HashMap::new(),
            relations: HashMap::new(),
        }
    }

    /// Fields in the one order every generator and listing uses: the primary
    /// key first, then alphabetical by name. `fields` is a HashMap, so nothing
    /// may iterate it directly where the order reaches an output.
    pub fn sorted_fields(&self) -> Vec<&Field> {
        let mut fields: Vec<&Field> = self.fields.values().collect();
        fields.sort_by(|a, b| {
            b.primary_key
                .cmp(&a.primary_key)
                .then_with(|| a.name.cmp(&b.name))
        });
        fields
    }

    /// Relations alphabetical by name (see `sorted_fields`).
    pub fn sorted_relations(&self) -> Vec<&Relation> {
        let mut relations: Vec<&Relation> = self.relations.values().collect();
        relations.sort_by(|a, b| a.name.cmp(&b.name));
        relations
    }

    pub fn add_field(&mut self, field: Field) {
        self.fields.insert(field.name.clone(), field);
    }

    pub fn add_relation(&mut self, relation: Relation) {
        self.relations.insert(relation.name.clone(), relation);
    }
}
