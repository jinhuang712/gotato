package mcp

import "encoding/json"

// slimSchema drops what costs tokens in every request and tells the model
// nothing: $schema, $id and examples, and a title equal to the tool's name
// (or, on a property, to the property's own name). It returns the schema as
// JSON with sorted keys, so the bytes are the same on every Instance. A
// schema that is absent or not an object is returned as the empty value.
func slimSchema(toolName string, schema any) []byte {
	if schema == nil {
		return nil
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal(encoded, &root); err != nil || root == nil {
		return nil
	}
	slimNode(root, toolName)
	out, err := json.Marshal(root)
	if err != nil {
		return nil
	}
	return out
}

// The JSON Schema keywords that hold schemas, by the form they hold them in.
// items is in two: it is one schema, or in older drafts a list of them.
var (
	schemaMembers  = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"}
	schemaChildren = []string{
		"items", "additionalProperties", "not", "if", "then", "else", "contains", "propertyNames",
		"unevaluatedItems", "unevaluatedProperties",
	}
	schemaLists = []string{"items", "anyOf", "oneOf", "allOf", "prefixItems"}
)

// slimNode walks the keywords that hold schemas. It never treats the name of
// a property as a keyword, so a property called "title" or "examples" stays.
func slimNode(node map[string]any, redundantTitle string) {
	delete(node, "$schema")
	delete(node, "$id")
	delete(node, "examples")
	if title, ok := node["title"].(string); ok && title == redundantTitle {
		delete(node, "title")
	}
	for _, key := range schemaMembers {
		slimMembers(node, key)
	}
	for _, key := range schemaChildren {
		slimChild(node[key])
	}
	for _, key := range schemaLists {
		slimList(node[key])
	}
}

// slimMembers slims each schema in the map under key; a member of
// "properties" drops a title equal to its own name.
func slimMembers(node map[string]any, key string) {
	members, ok := node[key].(map[string]any)
	if !ok {
		return
	}
	for name, member := range members {
		if child, ok := member.(map[string]any); ok {
			title := ""
			if key == "properties" {
				title = name
			}
			slimNode(child, title)
		}
	}
}

// slimChild slims value when it is a schema object.
func slimChild(value any) {
	if child, ok := value.(map[string]any); ok {
		slimNode(child, "")
	}
}

// slimList slims each schema object in value when it is a list.
func slimList(value any) {
	list, ok := value.([]any)
	if !ok {
		return
	}
	for _, member := range list {
		slimChild(member)
	}
}
