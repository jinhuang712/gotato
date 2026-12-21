package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// defaultsOf says what an error of the code says about its request when it is
// made: models.ErrorOf for the core's codes, the host package's own errors for its
// codes (not_writer is made with an address and is not run and retryable, as
// draining and overloaded are).
func defaultsOf(code models.ErrorCode) *models.RuntimeError {
	var sentinel *models.RuntimeError
	switch code {
	case host.CodeDraining:
		errors.As(host.ErrDraining, &sentinel)
	case host.CodeOverloaded:
		errors.As(host.ErrOverloaded, &sentinel)
	case host.CodeCannotResume:
		errors.As(host.ErrCannotResume, &sentinel)
	case host.CodeAlreadyExists:
		errors.As(host.ErrSessionExists, &sentinel)
	case host.CodeNotWriter:
		sentinel = &models.RuntimeError{Code: code, NotRun: true, Retryable: true}
	default:
		sentinel = models.ErrorOf(code, "x")
	}
	return sentinel
}

// docs/runtime/RUNBOOK.md keeps the one table of error codes: not run, retryable,
// HTTP status and exit code. This fails when a row and the code differ, when a
// code has no row, or when a row names a code that does not exist.
func TestRunbookErrorTableMatchesTheCode(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "runtime", "RUNBOOK.md"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[models.ErrorCode]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) < 6 || !strings.HasPrefix(strings.TrimSpace(cells[0]), "`") {
			continue
		}
		code := models.ErrorCode(strings.Trim(strings.TrimSpace(cells[0]), "`"))
		known := false
		for _, c := range append(models.ErrorCodes(), host.ErrorCodes()...) {
			known = known || c == code
		}
		if !known {
			continue // another table that starts with a code-like cell
		}
		seen[code] = true
		def := defaultsOf(code)
		for i, want := range []bool{def.NotRun, def.Retryable} {
			cell := strings.TrimSpace(cells[1+i])
			switch {
			case strings.HasPrefix(cell, "by cause"):
			case cell == "yes" || cell == "no":
				if (cell == "yes") != want {
					t.Errorf("%s: column %d says %q, the runtime's default is %v", code, 1+i, cell, want)
				}
			default:
				t.Errorf("%s: column %d = %q, want yes, no or by cause", code, 1+i, cell)
			}
		}
		if status, _ := strconv.Atoi(strings.TrimSpace(cells[3])); status != httpapi.StatusFor(def) {
			t.Errorf("%s: the table says HTTP %s, httpapi says %d", code, cells[3], httpapi.StatusFor(def))
		}
		if exit, _ := strconv.Atoi(strings.TrimSpace(cells[4])); exit != exitOfCode[code] {
			t.Errorf("%s: the table says exit %s, the tool exits %d", code, cells[4], exitOfCode[code])
		}
	}
	for _, code := range append(models.ErrorCodes(), host.ErrorCodes()...) {
		if !seen[code] {
			t.Errorf("docs/runtime/RUNBOOK.md has no row for %s", code)
		}
	}
}
