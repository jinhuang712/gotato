package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/profile"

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

func TestExitCodes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cases := []struct {
		args []string
		code int
	}{
		{[]string{}, ExitUsage},
		{[]string{"bogus"}, ExitUsage},
		{[]string{"run"}, ExitUsage},
		{[]string{"run", "--events", "xml", "hi"}, ExitUsage},
		{[]string{"run", "--model", "nope", "hi"}, ExitUsage},
		{[]string{"run", "--panel", "time", "hi"}, ExitUsage}, // the flag is gone
		{[]string{"session", "show", "missing"}, ExitNotFound},
		{[]string{"context", "inspect", "missing", "--json"}, ExitNotFound},
		{[]string{"events", "--session", "missing"}, ExitNotFound},
		{[]string{"run", "--model", "gateway", "hi"}, ExitError},
		{[]string{"help"}, ExitOK},
		{[]string{"version", "--json"}, ExitOK},
		{[]string{"version", "--bogus"}, ExitUsage},
		{[]string{"session", "--help"}, ExitOK},
		{[]string{"context", "--help"}, ExitOK},
		{[]string{"tools", "--help"}, ExitOK},
		{[]string{"session", "--json", "list"}, ExitOK},
	}
	for _, tc := range cases {
		code, out, errOut := h.run(tc.args...)
		if code != tc.code {
			t.Errorf("%v exit = %d, want %d\nstdout=%s\nstderr=%s", tc.args, code, tc.code, out, errOut)
		}
	}
	// Machine mode failures also put one JSON object on stdout.
	_, out, _ := h.run("session", "show", "missing", "--json")
	var failure map[string]any
	h.mustJSON(out, &failure)
	if failure["exit_code"] != float64(ExitNotFound) {
		t.Fatalf("failure json = %v", failure)
	}
}

// A new ErrorCode must be given an exit code on purpose: this fails until
// exitOfCode lists it.
func TestEveryErrorCodeHasAnExplicitExitCode(t *testing.T) {
	t.Parallel()
	all := append(models.ErrorCodes(), host.ErrorCodes()...)
	for _, code := range all {
		if _, ok := exitOfCode[code]; !ok {
			t.Errorf("error code %q has no exit code", code)
		}
	}
	if len(exitOfCode) != len(all) {
		t.Errorf("exitOfCode has %d entries, models.ErrorCodes and host.ErrorCodes list %d", len(exitOfCode), len(all))
	}
}

// The error object of a failed command says what the runtime says: the code,
// whether the command did not run, and whether running it again may succeed.
func TestFailureJSONCarriesCodeNotRunAndRetryable(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, tc := range []struct {
		args []string
		exit int
		code string
	}{
		{[]string{"session", "show", "missing", "--json"}, ExitNotFound, "not_found"},
		{[]string{"run", "--session", "missing", "--json", "hi"}, ExitNotFound, "not_found"},
		{[]string{"run", "--model", "nope", "--json", "hi"}, ExitUsage, "invalid_argument"},
		{[]string{"bogus", "--json"}, ExitUsage, "invalid_argument"},
	} {
		code, out, _ := h.run(tc.args...)
		var failure struct {
			ExitCode  int    `json:"exit_code"`
			Code      string `json:"code"`
			NotRun    *bool  `json:"not_run"`
			Retryable *bool  `json:"retryable"`
		}
		h.mustJSON(out, &failure)
		if code != tc.exit || failure.ExitCode != tc.exit || failure.Code != tc.code || failure.NotRun == nil || failure.Retryable == nil {
			t.Errorf("%v: exit %d, json %s; want exit %d, code %q, not_run and retryable set", tc.args, code, out, tc.exit, tc.code)
		}
		if tc.code == "not_found" && (!*failure.NotRun || *failure.Retryable) {
			t.Errorf("%v: not_found must be not run and not retryable: %s", tc.args, out)
		}
	}
}

func TestRunIncompleteExitCode(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	// A model that blocks until the run deadline cancels it makes the
	// deadline_exceeded outcome deterministic: a fast model can otherwise
	// finish before the wall-clock timer fires.
	block := make(chan struct{})
	defer close(block)
	model := testkit.NewFakeModel(testkit.Text("unreachable"))
	model.Block = block
	h.agents = []profile.AgentProfile{{Name: "blocking", Model: model, ModelName: "blocking", Instruction: defaultInstruction}}

	code, out, _ := h.run("run", "--model", "blocking", "--timeout", "20ms", "--json", "hello")
	if code != ExitRunIncomplete {
		t.Fatalf("exit = %d\n%s", code, out)
	}
	var outcome runOutcome
	h.mustJSON(out, &outcome)
	if outcome.Status != core.RunStatusDeadlineExceeded || outcome.Error == nil || outcome.SessionID == "" {
		t.Fatalf("outcome = %+v", outcome)
	}
}

// TestUsageErrorsHonorMachineFlags covers --json appearing after the command
// token or a bad subcommand flag, where ordinary flag parsing never reaches it.
func TestUsageErrorsHonorMachineFlags(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cases := [][]string{
		{"bogus", "--json"},
		{"run", "--bogus", "--json"},
		{"session", "bogus", "--json"},
	}
	for _, args := range cases {
		code, out, _ := h.run(args...)
		if code != ExitUsage {
			t.Errorf("%v exit = %d, want %d", args, code, ExitUsage)
			continue
		}
		var failure map[string]any
		h.mustJSON(out, &failure)
		if failure["exit_code"] != float64(ExitUsage) {
			t.Errorf("%v failure = %v", args, failure)
		}
	}
}

// TestMachineFlagScanIgnoresValues guards against treating a flag value that
// happens to equal "json"/"jsonl" as the machine-output flag.
func TestMachineFlagScanIgnoresValues(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	code, out, _ := h.run("run", "--model", "json", "hi")
	if code != ExitUsage {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("stdout should be empty without a real --json flag, got %q", out)
	}
}
