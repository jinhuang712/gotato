package core

import (
	"testing"
)

func TestSchemaIntegerTypeRejectsFraction(t *testing.T) {
	t.Parallel()
	schema := []byte(`{"type":"object","properties":{"count":{"type":"integer"}},"additionalProperties":false}`)
	if err := validateToolSchema(schema, []byte(`{"count":3}`)); err != nil {
		t.Fatalf("whole number rejected for an integer schema: %v", err)
	}
	if err := validateToolSchema(schema, []byte(`{"count":1.5}`)); err == nil {
		t.Fatal("fractional value accepted for an integer schema")
	}
	if err := validateToolSchema([]byte(`{"type":"number"}`), []byte(`1.5`)); err != nil {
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
				err := validateToolSchema([]byte(tc.schema), []byte(`{"extra_z":1,"extra_a":2}`))
				if err == nil || err.Error() != tc.want {
					t.Fatalf("validation error = %v, want %q", err, tc.want)
				}
			}
		})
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
	if err := validateToolSchema(schema, []byte(`{"steps":[{"title":"build","state":"done"}]}`)); err != nil {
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
			err := validateToolSchema(schema, []byte(tc.args))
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
