package accounts

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The configuration spec's table of the models file shows every key the file
// states, since a key outside it is a problem: a key added to Settings is added
// to the table.
func TestTheDocumentShowsEveryKeyOfTheModelsFile(t *testing.T) {
	raw, err := os.ReadFile("../../docs/harness/specs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	var table []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.HasPrefix(line, "|") {
			table = append(table, line)
		}
	}
	shown := strings.Join(table, "\n")
	keys := map[string]bool{}
	keysOf(reflect.TypeFor[Settings](), keys)
	if len(keys) < 20 {
		t.Fatalf("found %d keys of the models file, want those of the file, a provider, a model and its rates", len(keys))
	}
	var names []string
	for key := range keys {
		names = append(names, key)
	}
	slices.Sort(names)
	for _, key := range names {
		if !strings.Contains(shown, "`"+key+"`") {
			t.Errorf("the table of the models file does not show the key %q", key)
		}
	}
}

// keysOf adds the JSON keys of t and of every type it holds to keys.
func keysOf(t reflect.Type, keys map[string]bool) {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		keysOf(t.Elem(), keys)
	case reflect.Struct:
		for field := range t.Fields() {
			if name, _, _ := strings.Cut(field.Tag.Get("json"), ","); name != "" && name != "-" {
				keys[name] = true
			}
			keysOf(field.Type, keys)
		}
	}
}
