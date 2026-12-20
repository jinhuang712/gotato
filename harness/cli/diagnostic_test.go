package cli

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
)

func TestDiagnosticWrappedClientError(t *testing.T) {
	err := fmt.Errorf("submit: %w", &client.Error{
		Status:    503,
		Code:      "busy",
		Message:   "server busy",
		NotRun:    true,
		Retryable: true,
		Epoch:     "ep-7",
	})
	got := diagnostic(err, "retry later")
	want := map[string]any{
		"error":        err.Error(),
		"kind":         "failure",
		"exit_code":    1,
		"help":         "retry later",
		"code":         "busy",
		"not_run":      true,
		"retryable":    true,
		"record_epoch": "ep-7",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diagnostic() = %#v, want %#v", got, want)
	}
}

func TestDiagnosticClientErrorNonRetryable(t *testing.T) {
	err := fmt.Errorf("submit: %w", &client.Error{
		Status:    409,
		Code:      "conflict",
		Message:   "already applied",
		NotRun:    false,
		Retryable: false,
	})
	got := diagnostic(err, "")
	want := map[string]any{
		"error":     err.Error(),
		"kind":      "failure",
		"exit_code": 1,
		"help":      "",
		"code":      "conflict",
		"not_run":   false,
		"retryable": false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diagnostic() = %#v, want %#v", got, want)
	}
}

func TestDiagnosticClassification(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		hint     string
		wantKind string
		wantExit int
	}{
		{"usage", fmt.Errorf("bad flag: %w", ErrUsage), "see --help", "usage", exitUsage},
		{"timeout", fmt.Errorf("request: %w", context.DeadlineExceeded), "", "timeout", exitTimeout},
		{"interrupted", fmt.Errorf("aborted: %w", errInterrupted), "", "interrupted", exitInterrupted},
		{"failure", errors.New("boom"), "", "failure", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := diagnostic(tc.err, tc.hint)
			want := map[string]any{
				"error":     tc.err.Error(),
				"kind":      tc.wantKind,
				"exit_code": tc.wantExit,
				"help":      tc.hint,
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("diagnostic() = %#v, want %#v", got, want)
			}
		})
	}
}
