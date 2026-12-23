package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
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

// schema is a Tool's InputSchema as Core checks arguments against it. Core
// checks a JSON value rather than a Go struct, so `omitempty` on a Go field
// never changes what `required` means here.
//
// Every other keyword is carried to the Model and not enforced: description,
// format and the rest. One that is unknown, or that stands in a form Core does
// not read, is ignored rather than rejected, so a richer provider Schema still
// passes through unchanged.
type schema struct {
	Type string // object, array, string, boolean, number, integer or null
	Enum []any  // the value is one of these
	// Properties are the declared members, by name.
	Properties []property
	// Required are the members that must be present. Not nil, even when empty,
	// it says that the value is an object.
	Required []string
	Closed   bool    // additionalProperties is false: no undeclared member
	Items    *schema // of each array element
}

// property is a declared member of an object.
type property struct {
	name  string
	value *schema
}

// readSchema takes the keywords Core enforces from a decoded Schema.
func readSchema(declared map[string]any) *schema {
	s := &schema{}
	s.Type, _ = declared["type"].(string)
	s.Enum, _ = declared["enum"].([]any)
	if additional, ok := declared["additionalProperties"].(bool); ok {
		s.Closed = !additional
	}
	if items, ok := declared["items"].(map[string]any); ok {
		s.Items = readSchema(items)
	}
	if required, ok := declared["required"].([]any); ok {
		s.Required = make([]string, 0, len(required))
		for _, entry := range required {
			if name, ok := entry.(string); ok {
				s.Required = append(s.Required, name)
			}
		}
	}
	properties, _ := declared["properties"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		member, _ := properties[name].(map[string]any)
		s.Properties = append(s.Properties, property{name: name, value: readSchema(member)})
	}
	return s
}

// check says what is wrong with a decoded JSON value, whose place in the
// arguments path names, or returns nil. The text goes to the Model: it names
// what the Schema declares and never the value the provider sent.
func (s *schema) check(value any, path string) error {
	if !typeMatches(s.Type, value) {
		return fmt.Errorf("%s must be %s", path, s.Type)
	}
	if len(s.Enum) > 0 && !s.allows(value) {
		return fmt.Errorf("%s must be one of: %s", path, enumText(s.Enum))
	}
	switch value := value.(type) {
	case map[string]any:
		return s.checkMembers(value, path)
	case []any:
		if s.Required == nil && s.Items != nil {
			return s.Items.checkEach(value, path)
		}
	}
	if s.Required != nil {
		return fmt.Errorf("%s must be object", path)
	}
	return nil
}

// allows reports whether the enum holds value.
func (s *schema) allows(value any) bool {
	return slices.ContainsFunc(s.Enum, func(allowed any) bool { return reflect.DeepEqual(allowed, value) })
}

// checkEach checks every element of an array against s, the Schema of one.
func (s *schema) checkEach(items []any, path string) error {
	for i, item := range items {
		if err := s.check(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	return nil
}

// checkMembers checks the members of an object: the required ones, then those
// that are declared, then those that are not.
func (s *schema) checkMembers(object map[string]any, path string) error {
	for _, name := range s.Required {
		if _, exists := object[name]; !exists {
			return fmt.Errorf("%s.%s is required", path, name)
		}
	}
	for _, member := range s.Properties {
		if value, exists := object[member.name]; exists {
			if err := member.value.check(value, path+"."+member.name); err != nil {
				return err
			}
		}
	}
	if s.Closed {
		return s.checkUndeclared(object, path)
	}
	return nil
}

// checkUndeclared fails on a member of object that a closed Schema does not
// declare.
func (s *schema) checkUndeclared(object map[string]any, path string) error {
	declared := make([]string, 0, len(s.Properties))
	for _, member := range s.Properties {
		declared = append(declared, member.name)
	}
	for _, name := range slices.Sorted(maps.Keys(object)) {
		if slices.Contains(declared, name) {
			continue
		}
		if len(declared) == 0 {
			return fmt.Errorf("%s.%s is not allowed", path, name)
		}
		return fmt.Errorf("%s.%s is not allowed; allowed: %s", path, name, strings.Join(declared, ", "))
	}
	return nil
}

// enumText lists the values of an enum: a string without quotes, a number as Go
// prints it, and everything else as JSON.
func enumText(allowed []any) string {
	names := make([]string, 0, len(allowed))
	for _, value := range allowed {
		switch value.(type) {
		case string, float64:
			names = append(names, fmt.Sprint(value))
		default:
			names = append(names, jsonText(value))
		}
	}
	return strings.Join(names, ", ")
}

// jsonText is a decoded JSON value as JSON again, with < and > as they are.
func jsonText(value any) string {
	var out strings.Builder
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	// A value that came from JSON always encodes.
	_ = encoder.Encode(value)
	return strings.TrimSuffix(out.String(), "\n")
}

// typeMatches reports whether value is of the JSON type typ. A type Core does
// not know, or none, matches every value.
func typeMatches(typ string, value any) bool {
	switch typ {
	case "object":
		return isA[map[string]any](value)
	case "array":
		return isA[[]any](value)
	case "string":
		return isA[string](value)
	case "boolean":
		return isA[bool](value)
	case "number":
		return isA[float64](value)
	case "integer":
		number, ok := value.(float64)
		return ok && number == math.Trunc(number)
	case "null":
		return value == nil
	}
	return true
}

func isA[T any](value any) bool {
	_, ok := value.(T)
	return ok
}

// schemaCache keeps the decoded Schemas of the Tools that were called, by the
// ID of each, while their bytes stay. A ToolSource supplies its Tools anew on
// every Turn, mostly with the Schemas it gave before, and most Tools are never
// called. Only the Run in flight uses it, so it has no lock.
type schemaCache map[string]decodedSchema

type decodedSchema struct {
	source []byte
	schema *schema
}

// check says what is wrong with the arguments of a call to the Tool of spec, or
// returns nil. A Tool without a Schema takes everything.
func (c schemaCache) check(spec models.ToolSpec, arguments []byte) error {
	if len(spec.InputSchema) == 0 {
		return nil
	}
	declared, err := c.of(spec)
	if err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(arguments, &value); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return declared.check(value, "arguments")
}

// of is the decoded Schema of spec.
func (c schemaCache) of(spec models.ToolSpec) (*schema, error) {
	if kept, found := c[spec.ID]; found && bytes.Equal(kept.source, spec.InputSchema) {
		return kept.schema, nil
	}
	var declared map[string]any
	if err := json.Unmarshal(spec.InputSchema, &declared); err != nil {
		return nil, fmt.Errorf("invalid InputSchema: %w", err)
	}
	decoded := decodedSchema{source: spec.InputSchema, schema: readSchema(declared)}
	c[spec.ID] = decoded
	return decoded.schema, nil
}
