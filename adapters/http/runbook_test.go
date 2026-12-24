package http_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// asMade is an error of the code as it is made, which says whether the request
// ran and whether sending it again may help.
func asMade(code models.ErrorCode) *models.RuntimeError {
	for _, sentinel := range []error{host.ErrDraining, host.ErrOverloaded, host.ErrCannotResume, host.ErrSessionExists} {
		if made, ok := errors.AsType[*models.RuntimeError](sentinel); ok && made.Code == code {
			return made
		}
	}
	if code == host.CodeNotWriter {
		// It is made with the address of the writer, so it has no sentinel.
		return &models.RuntimeError{Code: code, NotRun: true, Retryable: true}
	}
	return models.ErrorOf(code, "x")
}

// errorRows are the rows of the table of error codes in the runbook, by code.
func errorRows(t *testing.T) map[models.ErrorCode][]string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "runtime", "RUNBOOK.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(text), "| Code | Not run | Retryable | HTTP |")
	table, _, _ = strings.Cut(table, "\n\n")
	rows := map[models.ErrorCode][]string{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		for i, cell := range cells {
			cells[i] = strings.TrimSpace(cell)
		}
		if len(cells) > 1 && strings.HasPrefix(cells[1], "`") {
			rows[models.ErrorCode(strings.Trim(cells[1], "`"))] = cells[2:]
		}
	}
	return rows
}

// The runbook keeps the one table of error codes, which an operator acts on:
// each code has a row that says what the code of the runtime says.
func TestTheRunbooksTableOfErrorsMatchesTheCode(t *testing.T) {
	rows, codes := errorRows(t), slices.Concat(models.ErrorCodes(), host.ErrorCodes())
	for code := range rows {
		if !slices.Contains(codes, code) {
			t.Errorf("the runbook has a row for %s, which is no code", code)
		}
	}
	yes := map[bool]string{true: "yes", false: "no"}
	for _, code := range codes {
		row, made := rows[code], asMade(code)
		if len(row) < 3 {
			t.Errorf("the runbook has no row for %s", code)
			continue
		}
		for i, want := range []string{yes[made.NotRun], yes[made.Retryable]} {
			if row[i] != want && row[i] != "by cause" {
				t.Errorf("%s: column %d says %q, the runtime says %q", code, i+2, row[i], want)
			}
		}
		if want := strconv.Itoa(httpapi.StatusFor(made)); row[2] != want {
			t.Errorf("%s: the runbook says HTTP %s, the API answers %s", code, row[2], want)
		}
	}
}
