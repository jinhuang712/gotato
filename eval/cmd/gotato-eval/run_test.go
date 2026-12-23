package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
)

// --dry-run prints the trials, with their variant, and runs none; a model with no rates is an
// error before anything runs; --max-cost is required.
func TestRunCommandChecksBeforeRunning(t *testing.T) {
	root := t.TempDir()
	stubTask(t, root, "a")
	var out bytes.Buffer
	args := []string{"--suite", "smoke", "--model", "anthropic/claude-haiku-5-5", "--max-cost", "0.1", "--tasks", root, "--trials", "2", "--variant", "short-prompt", "--dry-run"}
	if err := runCommand(context.Background(), args, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "a #2") || !strings.Contains(out.String(), "2 trials") || !strings.Contains(out.String(), "variant=short-prompt") {
		t.Errorf("dry run printed:\n%s", out.String())
	}
	noRates := []string{"--suite", "smoke", "--model", "nobody/nothing", "--max-cost", "0.1", "--tasks", root}
	if err := runCommand(context.Background(), noRates, &out); err == nil || !strings.Contains(err.Error(), "no rates") {
		t.Errorf("a model with no rates: %v", err)
	}
	noCap := []string{"--suite", "smoke", "--model", "anthropic/claude-haiku-5-5", "--tasks", root}
	if err := runCommand(context.Background(), noCap, &out); err == nil || !strings.Contains(err.Error(), "max-cost") {
		t.Errorf("no --max-cost: %v", err)
	}
}

// TestNewRunnerDoesNotClaimRecordForExtraTasks checks that private tasks log no eval/runs file.
func TestNewRunnerDoesNotClaimRecordForExtraTasks(t *testing.T) {
	root := t.TempDir()
	sharedDir := filepath.Join(root, "eval", "tasks")
	privateDir := t.TempDir()
	sharedTask := stubTask(t, sharedDir, "shared-one")
	privateTask := stubTask(t, privateDir, "private-one")
	bin := filepath.Join(t.TempDir(), "fake-gotato")

	r, err := runFlags{out: filepath.Join(t.TempDir(), "priv"), gotato: bin}.newRunner(t.Context(), repo(root), []task.Task{privateTask}, catalog.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	if r.run.record != "" {
		t.Fatalf("private run record=%q, want empty", r.run.record)
	}

	r2, err := runFlags{out: filepath.Join(t.TempDir(), "pub"), gotato: bin}.newRunner(t.Context(), repo(root), []task.Task{sharedTask}, catalog.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	wantRecord := filepath.Join(root, runsDir, "pub.jsonl")
	if r2.run.record != wantRecord {
		t.Fatalf("shared run record=%q, want %q", r2.run.record, wantRecord)
	}
}

func TestRunAcceptsGotatoBinary(t *testing.T) {
	args := []string{"--task", "example", "--model", "p/m", "--max-cost", "1"}
	if flags, err := parseRunFlags(append(args, "--gotato", "/path/to/binary"), io.Discard); err != nil || flags.gotato != "/path/to/binary" {
		t.Errorf("--gotato selected %q, %v", flags.gotato, err)
	}
	if _, err := parseRunFlags(append(args, "--gotato-run", "/path/to/binary"), io.Discard); err == nil {
		t.Error("obsolete flag was accepted")
	}
}
