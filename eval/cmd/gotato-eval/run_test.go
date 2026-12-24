package main

import (
	"bytes"
	"flag"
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
	args := []string{"run", "--suite", "smoke", "--model", "anthropic/claude-haiku-5-5", "--max-cost", "0.1", "--tasks", root, "--trials", "2", "--variant", "short-prompt", "--dry-run"}
	if err := dispatch(t.Context(), args, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "a #2") || !strings.Contains(out.String(), "2 trials") || !strings.Contains(out.String(), "variant=short-prompt") {
		t.Errorf("dry run printed:\n%s", out.String())
	}
	noRates := []string{"run", "--suite", "smoke", "--model", "nobody/nothing", "--max-cost", "0.1", "--tasks", root}
	if err := dispatch(t.Context(), noRates, &out); err == nil || !strings.Contains(err.Error(), "no rates") {
		t.Errorf("a model with no rates: %v", err)
	}
	noCap := []string{"run", "--suite", "smoke", "--model", "anthropic/claude-haiku-5-5", "--tasks", root}
	if err := dispatch(t.Context(), noCap, &out); err == nil || !strings.Contains(err.Error(), "max-cost") {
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

	r, err := (&runFlags{out: filepath.Join(t.TempDir(), "priv"), gotato: bin}).newRunner(t.Context(), repo(root), []task.Task{privateTask}, catalog.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	if r.run.record != "" {
		t.Fatalf("private run record=%q, want empty", r.run.record)
	}

	r2, err := (&runFlags{out: filepath.Join(t.TempDir(), "pub"), gotato: bin}).newRunner(t.Context(), repo(root), []task.Task{sharedTask}, catalog.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	wantRecord := filepath.Join(root, runsDir, "pub.jsonl")
	if r2.run.record != wantRecord {
		t.Fatalf("shared run record=%q, want %q", r2.run.record, wantRecord)
	}
}

// A folder that holds a run, and the name of a recorded one, are refused before
// anything is built, since the trials of two runs would read as one.
func TestARunNeedsAFolderAndARecordOfItsOwn(t *testing.T) {
	root := repo(t.TempDir())
	tasks := []task.Task{stubTask(t, root.path(tasksDir), "shared")}
	played := writeRun(t, trialOf(trialSpec{task: "shared", trial: 1}))
	recorded := filepath.Join(t.TempDir(), "same-name")
	if err := appendLine(root.path(runsDir, "same-name.jsonl"), trialOf(trialSpec{task: "shared", trial: 1})); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{played, recorded} {
		if _, err := (&runFlags{out: out}).newRunner(t.Context(), root, tasks, catalog.Rates{}); err == nil || !strings.Contains(err.Error(), "already") {
			t.Errorf("a run into %s gave %v", out, err)
		}
	}
}

func TestRunAcceptsGotatoBinary(t *testing.T) {
	var f runFlags
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f.bind(fs)
	if err := fs.Parse([]string{"--gotato", "/path/to/binary"}); err != nil || f.gotato != "/path/to/binary" {
		t.Errorf("--gotato selected %q, %v", f.gotato, err)
	}
	if err := fs.Parse([]string{"--gotato-run", "/path/to/binary"}); err == nil {
		t.Error("obsolete flag was accepted")
	}
}
