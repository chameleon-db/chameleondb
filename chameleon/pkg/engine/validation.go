package engine

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// VALIDATION STRATEGY
//
// ChameleonDB uses a HYBRID validation model:
//
// Layer 1 (Go Validator) - Fast-fail validations:
//   - Schema existence (entity, fields)
//   - Type correctness (string, int, UUID)
//   - Format validation (email, UUID)
//   - NOT NULL constraints
//   - Safety guards (UPDATE/DELETE without WHERE)
//
// Layer 2 (DB) - Integrity validations:
//   - UNIQUE constraints
//   - FOREIGN KEY constraints
//   - CHECK constraints
//   - Triggers and complex rules
//
// This approach:
//   - Avoids unnecessary round-trips (validate types in Go)
//   - Delegates integrity to DB (UNIQUE, FK handled correctly)
//   - Provides clear error messages (mapped via error_mapping.go)
//

// VALIDATOR CONFIG

type ValidatorConfig struct {
	StrictTypes bool
	ValidateFK  bool
}

func DefaultValidatorConfig() ValidatorConfig {
	return ValidatorConfig{
		StrictTypes: true,
		ValidateFK:  true,
	}
}

// VALIDATOR

type Validator struct {
	schema *Schema
	config ValidatorConfig
}

func NewValidator(schema *Schema, config ValidatorConfig) *Validator {
	return &Validator{
		schema: schema,
		config: config,
	}
}

// INSERT VALIDATION

func (v *Validator) ValidateInsertInput(
	entity string,
	fields map[string]interface{},
) error {
	ent := v.schema.GetEntity(entity)
	if ent == nil {
		return &UnknownEntityError{
			Entity:    entity,
			Available: v.getAvailableEntities(),
		}
	}

	for fieldName, value := range fields {
		if err := v.validateInsertField(ent, fieldName, value); err != nil {
			return err
		}
	}

	return v.validateRequiredFields(ent, fields)
}

func (v *Validator) validateInsertField(
	ent *Entity,
	fieldName string,
	value interface{},
) error {
	field, ok := ent.Fields[fieldName]
	if !ok {
		return &UnknownFieldError{
			Entity:    ent.Name,
			Field:     fieldName,
			Available: v.getAvailableFields(ent),
		}
	}

	if err := v.validateFieldType(field, fieldName, value); err != nil {
		return err
	}

	if err := v.validateFieldFormat(fieldName, value); err != nil {
		return err
	}

	if value == nil && !field.Nullable {
		return &NotNullError{
			Field:      fieldName,
			Suggestion: "Provide a value for this field",
		}
	}

	return nil
}

// UPDATE VALIDATION

func (v *Validator) ValidateUpdateInput(
	entity string,
	filters map[string]interface{},
	updates map[string]interface{},
) error {
	ent := v.schema.GetEntity(entity)
	if len(updates) == 0 {
		return &SafetyError{
			Operation:  "update_with_no_fields",
			Message:    "UPDATE requires at least one field to update",
			Suggestion: "Use Set() to specify fields to update",
		}
	}
	if ent == nil {
		return &UnknownEntityError{
			Entity:    entity,
			Available: v.getAvailableEntities(),
		}
	}

	if len(filters) == 0 {
		return &SafetyError{
			Operation:  "update_without_filter",
			Message:    "UPDATE requires a WHERE clause",
			Suggestion: "Use Filter() to restrict which rows are updated",
		}
	}

	for fieldName := range filters {
		if _, ok := ent.Fields[fieldName]; !ok {
			return &UnknownFieldError{
				Entity:    ent.Name,
				Field:     fieldName,
				Available: v.getAvailableFields(ent),
			}
		}
	}

	meta, err := v.schema.RuntimeEntity(entity)
	if err != nil {
		return err
	}
	for fieldName, value := range updates {
		field, ok := ent.Fields[fieldName]
		if !ok {
			return &UnknownFieldError{
				Entity:    ent.Name,
				Field:     fieldName,
				Available: v.getAvailableFields(ent),
			}
		}

		if meta.IsPrimary(fieldName) {
			return &ConstraintError{
				Type:       "primary_key",
				Field:      fieldName,
				Suggestion: "Primary keys cannot be updated",
			}
		}

		if err := v.validateFieldType(field, fieldName, value); err != nil {
			return err
		}
	}

	return nil
}

// DELETE VALIDATION

func (v *Validator) ValidateDeleteInput(
	entity string,
	filters map[string]interface{},
	forceDeleteAll bool,
) error {
	ent := v.schema.GetEntity(entity)
	if ent == nil {
		return &UnknownEntityError{
			Entity:    entity,
			Available: v.getAvailableEntities(),
		}
	}

	if len(filters) == 0 && !forceDeleteAll {
		return &SafetyError{
			Operation:  "delete_without_filter",
			Message:    "DELETE without WHERE is blocked",
			Suggestion: "Use Filter() to restrict which rows are deleted",
		}
	}

	for fieldName := range filters {
		if _, ok := ent.Fields[fieldName]; !ok {
			return &UnknownFieldError{
				Entity:    ent.Name,
				Field:     fieldName,
				Available: v.getAvailableFields(ent),
			}
		}
	}

	return nil
}

// FIELD TYPE VALIDATION

func (v *Validator) validateFieldType(
	field *Field,
	fieldName string,
	value interface{},
) error {
	if value == nil {
		if field.Nullable {
			return nil
		}
		return &NotNullError{
			Field:      fieldName,
			Suggestion: "This field cannot be null",
		}
	}

	switch field.Type.Kind {
	case "UUID":
		str, ok := value.(string)
		if !ok || !isValidUUID(str) {
			return &FieldFormatError{
				Field:      fieldName,
				Format:     "UUID",
				Value:      fmt.Sprintf("%v", value),
				Suggestion: "Use uuid.New().String()",
			}
		}

	case "String":
		if _, ok := value.(string); !ok {
			return &TypeMismatchError{
				Field:        fieldName,
				ExpectedType: "string",
				ReceivedType: fmt.Sprintf("%T", value),
				Value:        value,
				Suggestion:   "Pass a string",
			}
		}
	}

	return nil
}

// FORMAT VALIDATION

func (v *Validator) validateFieldFormat(
	fieldName string,
	value interface{},
) error {
	str, ok := value.(string)
	if !ok || str == "" {
		return nil
	}

	if strings.Contains(strings.ToLower(fieldName), "email") {
		if !isValidEmail(str) {
			return &FieldFormatError{
				Field:      fieldName,
				Format:     "email",
				Value:      str,
				Suggestion: "Use a valid email address",
			}
		}
	}

	return nil
}

// REQUIRED FIELDS

func (v *Validator) validateRequiredFields(
	ent *Entity,
	provided map[string]interface{},
) error {
	// Sorted by name so that the field reported when several are missing does
	// not depend on map iteration order.
	for _, name := range sortedFieldNames(ent) {
		field := ent.Fields[name]
		if field.Nullable || field.Default != nil || field.PrimaryKey {
			continue
		}

		if _, ok := provided[field.Name]; !ok {
			return &NotNullError{
				Field:      field.Name,
				Suggestion: "This field is required",
			}
		}
	}
	return nil
}

// HELPERS

func (v *Validator) getAvailableFields(ent *Entity) []string {
	return sortedFieldNames(ent)
}

// sortedFieldNames returns the field names in alphabetical order.
func sortedFieldNames(ent *Entity) []string {
	names := make([]string, 0, len(ent.Fields))
	for name := range ent.Fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (v *Validator) getAvailableEntities() []string {
	var entities []string
	for _, ent := range v.schema.Entities {
		entities = append(entities, ent.Name)
	}
	return entities
}

func isValidUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

func isValidEmail(s string) bool {
	re := regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	return re.MatchString(s)
}
