package contract

import "strings"

const keySeparator = ":"

// RuleKey is the identity of a rule across layers and folders: the layer it
// comes from, the folder or the store that holds it, and its name.
func RuleKey(layer, source, slug string) string {
	return layer + keySeparator + source + keySeparator + slug
}

// RuleName is what a key says of its rule.
type RuleName struct{ Layer, Source, Slug string }

// ParseRuleKey reads a key that RuleKey wrote, and is false for any other text. A
// source may hold the separator, and a layer and a slug do not.
func ParseRuleKey(key string) (RuleName, bool) {
	layer, rest, _ := strings.Cut(key, keySeparator)
	source, slug, ok := strings.CutLast(rest, keySeparator)
	return RuleName{Layer: layer, Source: source, Slug: slug}, ok && slug != ""
}
