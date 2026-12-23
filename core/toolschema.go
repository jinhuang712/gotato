package core

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

func validateToolSpec(spec models.ToolSpec) *models.RuntimeError {
	if strings.TrimSpace(spec.ID) == "" {
		return runtimeError(models.CodeInvalidArgument, "ToolSpec", "Tool ID is empty", nil)
	}
	if !spec.Effect.Valid() {
		return runtimeError(models.CodeInvalidArgument, "ToolSpec", "unknown Effect "+string(spec.Effect), nil)
	}
	if spec.InputSchema != nil {
		// Only the first level is decoded: the specs are checked on every Turn.
		var schema map[string]json.RawMessage
		if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
			return runtimeError(models.CodeInvalidArgument, "ToolSpec", "invalid InputSchema", err)
		}
		if schema == nil {
			return runtimeError(models.CodeInvalidArgument, "ToolSpec", "InputSchema must be an object", nil)
		}
	}
	return nil
}

// toolArguments are a call's arguments as its Tool takes them, a copy without
// the tool call recap (ToolCallRecapArgument). The call in the history keeps
// it, so a Segment keeps it on the call's line.
func toolArguments(arguments []byte) []byte {
	// [CONTRACT] every Tool takes a tool call recap, declared or not: a model that writes one on each call must not fail a Tool that does not declare it.
	if _, rest, found := text.SplitMember(arguments, ToolCallRecapArgument); found {
		return rest
	}
	return slices.Clone(arguments)
}

// validateToolSchema checks Tool arguments against the supported JSON Schema
// subset. Core validates a JSON value rather than a Go struct, so `omitempty`
// on a Go field never changes what `required` means here.
//
// Enforced:
//
//	type                  object, array, string, boolean, number, integer, null
//	enum                  value must match one of the declared entries
//	properties            recursive validation of declared members
//	required              declared member must be present
//	additionalProperties  false rejects undeclared members
//	items                 recursive validation of each array element
//
// Carried to the Model but not enforced by Core: description, format, and
// every other keyword. An unknown keyword is ignored rather than rejected, so
// a richer provider Schema still passes through unchanged.
func validateToolSchema(schema, arguments []byte) error {
	if len(schema) == 0 {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return fmt.Errorf("invalid InputSchema: %w", err)
	}
	var value any
	if err := json.Unmarshal(arguments, &value); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return validateSchemaValue(root, value, "arguments")
}

func validateSchemaValue(schema map[string]any, value any, path string) error {
	if typ, ok := schema["type"].(string); ok && !schemaTypeMatches(typ, value) {
		return fmt.Errorf("%s must be %s", path, typ)
	}
	if err := checkSchemaEnum(schema, value, path); err != nil {
		return err
	}
	if err := checkSchemaRequired(schema, value, path); err != nil {
		return err
	}
	if err := checkSchemaItems(schema, value, path); err != nil {
		return err
	}
	properties, _ := schema["properties"].(map[string]any)
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	if err := checkSchemaProperties(properties, object, path); err != nil {
		return err
	}
	return checkSchemaAdditional(schema, properties, object, path)
}

// checkSchemaEnum fails when the Schema declares an enum the value is not in.
func checkSchemaEnum(schema map[string]any, value any, path string) error {
	if allowed, ok := schema["enum"].([]any); ok && len(allowed) > 0 {
		if !enumAllows(allowed, value) {
			// The allowed values come from the declared Schema, so naming
			// them is safe. The received value is provider payload and stays
			// out of the message.
			return fmt.Errorf("%s must be one of: %s", path, describeEnum(allowed))
		}
	}
	return nil
}

// checkSchemaRequired fails when a required member is missing, or the value is no object.
func checkSchemaRequired(schema map[string]any, value any, path string) error {
	required, ok := schema["required"].([]any)
	if !ok {
		return nil
	}
	object, isObject := value.(map[string]any)
	if !isObject {
		return fmt.Errorf("%s must be object", path)
	}
	for _, raw := range required {
		name, isString := raw.(string)
		if isString {
			if _, exists := object[name]; !exists {
				return fmt.Errorf("%s.%s is required", path, name)
			}
		}
	}
	return nil
}

// checkSchemaItems validates each array element against the declared items Schema.
func checkSchemaItems(schema map[string]any, value any, path string) error {
	itemSchema, ok := schema["items"].(map[string]any)
	if !ok {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	for i, item := range items {
		if err := validateSchemaValue(itemSchema, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

// checkSchemaProperties validates each present member against its declared Schema.
func checkSchemaProperties(properties, object map[string]any, path string) error {
	for name, rawSchema := range properties {
		if raw, exists := object[name]; exists {
			if child, ok := rawSchema.(map[string]any); ok {
				if err := validateSchemaValue(child, raw, path+"."+name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// checkSchemaAdditional fails on an undeclared member when additionalProperties is false.
func checkSchemaAdditional(schema, properties, object map[string]any, path string) error {
	if additional, ok := schema["additionalProperties"].(bool); ok && !additional {
		for _, name := range slices.Sorted(maps.Keys(object)) {
			if _, declared := properties[name]; !declared {
				if len(properties) > 0 {
					allowed := slices.Sorted(maps.Keys(properties))
					return fmt.Errorf("%s.%s is not allowed; allowed: %s", path, name, strings.Join(allowed, ", "))
				}
				return fmt.Errorf("%s.%s is not allowed", path, name)
			}
		}
	}
	return nil
}

// enumAllows compares a decoded JSON value against the declared enum. Both
// sides come from encoding/json, so the dynamic types are limited to string,
// float64, bool, and nil.
func enumAllows(allowed []any, value any) bool {
	for _, candidate := range allowed {
		if enumMatches(candidate, value) {
			return true
		}
	}
	return false
}

// enumMatches reports whether value equals candidate, one value of an enum.
func enumMatches(candidate, value any) bool {
	switch expected := candidate.(type) {
	case string:
		return equalAs(expected, value)
	case float64:
		return equalAs(expected, value)
	case bool:
		return equalAs(expected, value)
	case nil:
		return value == nil
	}
	return false
}

// equalAs reports whether value is a T equal to expected.
func equalAs[T comparable](expected T, value any) bool {
	actual, ok := value.(T)
	return ok && actual == expected
}

func describeEnum(allowed []any) string {
	names := make([]string, 0, len(allowed))
	for _, candidate := range allowed {
		names = append(names, fmt.Sprintf("%v", candidate))
	}
	return strings.Join(names, ", ")
}

func schemaTypeMatches(typ string, value any) bool {
	switch typ {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		number, ok := value.(float64)
		return ok && number == math.Trunc(number)
	case "null":
		return value == nil
	default:
		return true
	}
}
