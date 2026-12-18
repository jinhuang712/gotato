package core

import (
	"testing"
)

func TestSchemaIntegerTypeRejectsFraction(t *testing.T) {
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
