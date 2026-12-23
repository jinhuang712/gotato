package models

import (
	"cmp"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// inputSchemaFor derives the object Schema that Core validates arguments
// against. It uses the subset Core checks: type, properties, required, items,
// additionalProperties, enum and description. A type that the Schema could not
// describe as encoding/json reads it is refused, here at the construction of
// the Tool and not at a call.
func inputSchemaFor(typ reflect.Type) (map[string]any, error) {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return nil, fmt.Errorf("input type must be a struct, found %s", typ.Kind())
	}
	schema, err := schemaBuilder{open: map[reflect.Type]bool{}}.value(typ)
	if err == nil && schema["type"] != "object" {
		return nil, fmt.Errorf("input type %s is not read as an object", typ)
	}
	return schema, err
}

// schemaBuilder derives the Schema of a type and of the types in it. open holds
// the types it is in the middle of, so a recursive one, a struct or a list such
// as `type List []List`, is refused before the stack overflows.
type schemaBuilder struct{ open map[reflect.Type]bool }

// enter opens typ until leave is called, or refuses it when it is open already.
func (b schemaBuilder) enter(typ reflect.Type) (leave func(), err error) {
	if b.open[typ] {
		return nil, fmt.Errorf("recursive type %s", typ)
	}
	b.open[typ] = true
	return func() { delete(b.open, typ) }, nil
}

// value is the Schema of a type: that of its own form when it has one, and else
// of its kind.
func (b schemaBuilder) value(typ reflect.Type) (map[string]any, error) {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	pointer := reflect.PointerTo(typ)
	switch {
	case typ == reflect.TypeFor[json.RawMessage]():
		return map[string]any{}, nil
	case typ == reflect.TypeFor[time.Time]():
		return map[string]any{"type": "string", "format": "date-time"}, nil
	case pointer.Implements(reflect.TypeFor[json.Unmarshaler]()):
		return nil, fmt.Errorf("type %s decodes itself with UnmarshalJSON, and nothing says what it takes", typ)
	case pointer.Implements(reflect.TypeFor[encoding.TextUnmarshaler]()):
		return map[string]any{"type": "string"}, nil
	}
	return b.kind(typ)
}

// kind is the Schema of a type by its kind.
func (b schemaBuilder) kind(typ reflect.Type) (map[string]any, error) {
	if name, ok := scalarKinds[typ.Kind()]; ok {
		return map[string]any{"type": name}, nil
	}
	switch typ.Kind() {
	case reflect.Interface:
		if typ.NumMethod() == 0 {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("unsupported interface type %s", typ)
	case reflect.Slice, reflect.Array:
		return b.list(typ)
	case reflect.Map:
		return b.dictionary(typ)
	case reflect.Struct:
		return b.object(typ)
	default:
		return nil, fmt.Errorf("unsupported type %s", typ)
	}
}

// scalarKinds are the kinds of a single value, with their type in a Schema.
var scalarKinds = map[reflect.Kind]string{
	reflect.String: "string",
	reflect.Bool:   "boolean",
	reflect.Int:    "integer", reflect.Int8: "integer", reflect.Int16: "integer", reflect.Int32: "integer", reflect.Int64: "integer",
	reflect.Uint: "integer", reflect.Uint8: "integer", reflect.Uint16: "integer", reflect.Uint32: "integer", reflect.Uint64: "integer",
	reflect.Float32: "number", reflect.Float64: "number",
}

// list is the Schema of a slice or an array. encoding/json writes a []byte as a
// base64 string, but a [N]byte as an array of numbers.
func (b schemaBuilder) list(typ reflect.Type) (map[string]any, error) {
	if typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.Uint8 {
		return map[string]any{"type": "string"}, nil
	}
	leave, err := b.enter(typ)
	if err != nil {
		return nil, err
	}
	defer leave()
	items, err := b.value(typ.Elem())
	if err != nil {
		return nil, err
	}
	return map[string]any{"type": "array", "items": items}, nil
}

// dictionary is the Schema of a map, whose key must be a string.
func (b schemaBuilder) dictionary(typ reflect.Type) (map[string]any, error) {
	if typ.Key().Kind() != reflect.String {
		return nil, fmt.Errorf("map key must be a string, found %s", typ.Key().Kind())
	}
	leave, err := b.enter(typ)
	if err != nil {
		return nil, err
	}
	defer leave()
	values, err := b.value(typ.Elem())
	if err != nil {
		return nil, err
	}
	return map[string]any{"type": "object", "additionalProperties": values}, nil
}

// object is the Schema of a struct.
func (b schemaBuilder) object(typ reflect.Type) (map[string]any, error) {
	fields := objectFields{properties: map[string]any{}}
	if err := b.addFields(typ, &fields); err != nil {
		return nil, err
	}
	schema := map[string]any{"type": "object", "properties": fields.properties, "additionalProperties": false}
	if len(fields.required) > 0 {
		schema["required"] = fields.required
	}
	return schema, nil
}

// objectFields are the properties of an object, and the names of those that
// must be given.
type objectFields struct {
	properties map[string]any
	required   []any
}

// addFields adds the fields of a struct to fields, following encoding/json.
func (b schemaBuilder) addFields(typ reflect.Type, fields *objectFields) error {
	leave, err := b.enter(typ)
	if err != nil {
		return err
	}
	defer leave()
	for field := range typ.Fields() {
		if err := b.addField(field, fields); err != nil {
			return err
		}
	}
	return nil
}

// addField adds one struct field to fields.
func (b schemaBuilder) addField(field reflect.StructField, fields *objectFields) error {
	tag := field.Tag.Get("json")
	if tag == "-" {
		return nil
	}
	name, options, _ := strings.Cut(tag, ",")
	if err := checkJSONOptions(options, field.Name); err != nil {
		return err
	}
	if embedded, ok := embeddedStruct(field, name); ok {
		// encoding/json promotes the exported fields of an embedded struct even
		// when its type is unexported, so it comes before the check below.
		return b.addFields(embedded, fields)
	}
	if !field.IsExported() {
		return nil
	}
	name = cmp.Or(name, field.Name)
	if _, duplicate := fields.properties[name]; duplicate {
		return fmt.Errorf("duplicate property name %q", name)
	}
	property, err := b.property(field)
	if err != nil {
		return fmt.Errorf("field %s: %w", field.Name, err)
	}
	fields.properties[name] = property
	if !fieldOptional(field, options) {
		fields.required = append(fields.required, name)
	}
	return nil
}

// property is the Schema of a field, with what its description and enum tags
// say.
func (b schemaBuilder) property(field reflect.StructField) (map[string]any, error) {
	property, err := b.value(field.Type)
	if err != nil {
		return nil, err
	}
	if description := field.Tag.Get("description"); description != "" {
		property["description"] = description
	}
	if values := enumValues(field.Tag.Get("enum")); len(values) > 0 {
		if property["type"] != "string" {
			return nil, errors.New("an enum tag lists strings, and the field is not one")
		}
		property["enum"] = values
	}
	return property, nil
}

// checkJSONOptions refuses an option of a json tag that the Schema cannot
// represent. Every option but omitempty and omitzero, such as ",string",
// changes how a field is written, so the Schema would describe what the decoder
// refuses.
func checkJSONOptions(options, fieldName string) error {
	for option := range strings.SplitSeq(options, ",") {
		if option != "" && option != "omitempty" && option != "omitzero" {
			return fmt.Errorf("unsupported json option %q on field %s", option, fieldName)
		}
	}
	return nil
}

// embeddedStruct returns the struct type of an untagged embedded field, if it
// is one.
func embeddedStruct(field reflect.StructField, name string) (reflect.Type, bool) {
	if !field.Anonymous || name != "" {
		return nil, false
	}
	embedded := field.Type
	for embedded.Kind() == reflect.Pointer {
		embedded = embedded.Elem()
	}
	return embedded, embedded.Kind() == reflect.Struct
}

// enumValues splits an enum tag into its non-empty, trimmed values.
func enumValues(enum string) []any {
	var values []any
	for value := range strings.SplitSeq(enum, ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// fieldOptional reports whether a field may be left out of the arguments.
func fieldOptional(field reflect.StructField, options string) bool {
	return field.Type.Kind() == reflect.Pointer || strings.Contains(options, "omitempty") || strings.Contains(options, "omitzero")
}
