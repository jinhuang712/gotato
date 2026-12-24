package core

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// checkArguments checks arguments against a Schema as a call of its Tool does.
func checkArguments(declared, arguments []byte) error {
	return schemaCache{}.check(models.ToolSpec{ID: "t", InputSchema: declared}, arguments)
}

func TestSchemaIntegerTypeRejectsFraction(t *testing.T) {
	t.Parallel()
	schema := []byte(`{"type":"object","properties":{"count":{"type":"integer"}},"additionalProperties":false}`)
	if err := checkArguments(schema, []byte(`{"count":3}`)); err != nil {
		t.Fatalf("whole number rejected for an integer schema: %v", err)
	}
	if err := checkArguments(schema, []byte(`{"count":1.5}`)); err == nil {
		t.Fatal("fractional value accepted for an integer schema")
	}
	if err := checkArguments([]byte(`{"type":"number"}`), []byte(`1.5`)); err != nil {
		t.Fatalf("fractional value rejected for a number schema: %v", err)
	}
}

func TestSchemaAdditionalPropertiesReportsSortedKeys(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, schema, want string
	}{
		{
			name:   "declared properties",
			schema: `{"type":"object","properties":{"zebra":{},"middle":{},"apple":{}},"additionalProperties":false}`,
			want:   "arguments.extra_a is not allowed; allowed: apple, middle, zebra",
		},
		{
			name:   "no declared properties",
			schema: `{"type":"object","additionalProperties":false}`,
			want:   "arguments.extra_a is not allowed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 32 {
				err := checkArguments([]byte(tc.schema), []byte(`{"extra_z":1,"extra_a":2}`))
				if err == nil || err.Error() != tc.want {
					t.Fatalf("validation error = %v, want %q", err, tc.want)
				}
			}
		})
	}
}

// Two wrong arguments give the same message on every call, that of the member
// whose name sorts first.
func TestSchemaReportsWrongMembersInOrder(t *testing.T) {
	t.Parallel()
	schema := []byte(`{"properties":{"b":{"type":"string"},"a":{"type":"string"},"c":{"type":"string"}}}`)
	for range 32 {
		err := checkArguments(schema, []byte(`{"c":1,"b":2,"a":3}`))
		if want := "arguments.a must be string"; err == nil || err.Error() != want {
			t.Fatalf("validation error = %v, want %q", err, want)
		}
	}
}

func TestSchemaEnumOfAnyValue(t *testing.T) {
	t.Parallel()
	schema := []byte(`{"enum":["x",1.5,true,null,[1,"<a>"],{"a":[1]}]}`)
	for _, allowed := range []string{`"x"`, `1.5`, `true`, `null`, `[1,"<a>"]`, `{"a":[1.0]}`} {
		if err := checkArguments(schema, []byte(allowed)); err != nil {
			t.Errorf("%s was refused: %v", allowed, err)
		}
	}
	for _, refused := range []string{`"y"`, `1`, `false`, `[1]`, `{"a":1}`} {
		err := checkArguments(schema, []byte(refused))
		if want := `arguments must be one of: x, 1.5, true, null, [1,"<a>"], {"a":[1]}`; err == nil || err.Error() != want {
			t.Errorf("%s: error = %v, want %q", refused, err, want)
		}
	}
}

// A keyword in a form Core does not know is left to the provider.
func TestSchemaIgnoresAFormItDoesNotKnow(t *testing.T) {
	t.Parallel()
	schema := []byte(`{"type":["string","null"],"enum":"a","required":[1],"properties":{"p":true},"items":[{"type":"string"}],"additionalProperties":{}}`)
	if err := checkArguments(schema, []byte(`{"p":1,"q":2}`)); err != nil {
		t.Fatal(err)
	}
}

// A value that its Schema lets be no object is not held to the members that an
// object must have, which is how a provider asks for an optional member.
func TestRequiredSaysNothingOfAValueThatIsNoObject(t *testing.T) {
	t.Parallel()
	for _, member := range []string{
		`{"type":["object","null"],"properties":{"a":{}},"required":["a"]}`,
		`{"anyOf":[{"type":"object"},{"type":"null"}],"required":["a"]}`,
		`{"items":{"type":"string"},"required":["a"]}`,
	} {
		schema := []byte(`{"type":"object","properties":{"p":` + member + `},"required":["p"]}`)
		if err := checkArguments(schema, []byte(`{"p":null}`)); err != nil {
			t.Errorf("null for %s: %v", member, err)
		}
		if err := checkArguments(schema, []byte(`{"p":{}}`)); err == nil || err.Error() != "arguments.p.a is required" {
			t.Errorf("an object without its member for %s: %v", member, err)
		}
	}
}

// A Schema is decoded once while its bytes stay, and again when they change.
func TestSchemaIsKeptWhileItsBytesStay(t *testing.T) {
	t.Parallel()
	cache := schemaCache{}
	spec := models.ToolSpec{ID: "t", InputSchema: []byte(`{"type":"object"}`)}
	first, err := cache.of(spec)
	if err != nil {
		t.Fatal(err)
	}
	spec.InputSchema = []byte(`{"type":"object"}`)
	if again, _ := cache.of(spec); again != first {
		t.Fatal("the same Schema was decoded twice")
	}
	spec.InputSchema = []byte(`{"type":"array"}`)
	if changed, _ := cache.of(spec); changed.Type != "array" {
		t.Fatalf("a changed Schema kept its old type %q", changed.Type)
	}
}

func TestSchemaArrayItemsValidation(t *testing.T) {
	t.Parallel()
	schema := []byte(`{
		"type":"object",
		"properties":{
			"steps":{
				"type":"array",
				"items":{
					"type":"object",
					"properties":{
						"title":{"type":"string"},
						"state":{"type":"string","enum":["pending","in_progress","done"]}
					},
					"required":["title","state"],
					"additionalProperties":false
				}
			}
		},
		"additionalProperties":false
	}`)
	if err := checkArguments(schema, []byte(`{"steps":[{"title":"build","state":"done"}]}`)); err != nil {
		t.Fatalf("valid array items rejected: %v", err)
	}
	for _, tc := range []struct {
		name, args, want string
	}{
		{
			name: "undeclared key in array item",
			args: `{"steps":[{"title":"build","state":"done","status":"done"}]}`,
			want: "arguments.steps[0].status is not allowed; allowed: state, title",
		},
		{
			name: "missing required key in second item",
			args: `{"steps":[{"title":"a","state":"done"},{"title":"b"}]}`,
			want: "arguments.steps[1].state is required",
		},
		{
			name: "invalid enum in array item",
			args: `{"steps":[{"title":"a","state":"completed"}]}`,
			want: "arguments.steps[0].state must be one of: pending, in_progress, done",
		},
		{
			name: "wrong type in array item",
			args: `{"steps":["not an object"]}`,
			want: "arguments.steps[0] must be object",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkArguments(schema, []byte(tc.args))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("validation error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestNextIDSeparatesNonceAndCounter(t *testing.T) {
	t.Parallel()
	a, b := nextID("message"), nextID("message")
	if a == b {
		t.Fatalf("nextID returned duplicate %q", a)
	}
	wantPrefix := "message-" + processNonce + "-"
	for _, id := range []string{a, b} {
		if len(id) <= len(wantPrefix) || id[:len(wantPrefix)] != wantPrefix {
			t.Fatalf("nextID = %q, want prefix %q", id, wantPrefix)
		}
	}
}
