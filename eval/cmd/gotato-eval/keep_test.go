package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// keep writes a run's lines without the calls' arguments, the final text
// and the folder, replaces a file of the same name, and report reads the
// kept file as it reads the run.
func TestKeepWritesABaseline(t *testing.T) {
	run := writeRun(t, trialOf(trialSpec{task: "t", trial: 1, pass: true, requests: 4, cost: 1, edits: 2}), trialOf(trialSpec{task: "t", trial: 2, pass: true, requests: 6, cost: 1, edits: 3}))
	dir := t.TempDir()
	var out strings.Builder
	for range 2 {
		if err := dispatch(t.Context(), []string{"keep", "--dir", dir, run, "v0.2"}, &out); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "v0.2.jsonl")
	if !strings.Contains(out.String(), "kept 2 lines in "+path) {
		t.Errorf("keep printed %q", out.String())
	}
	kept, err := readTrials(path)
	if err != nil || len(kept) != 2 {
		t.Fatalf("kept %d lines, %v; want 2, the file replaced", len(kept), err)
	}
	l := kept[0]
	if l.Dir != "" || l.Trace.Final.Text != "" || l.Trace.Calls[0].Arguments != "" || l.Trace.Calls[0].Tool != "edit" {
		t.Errorf("a kept line holds %+v", l)
	}
	var fromRun, fromKept strings.Builder
	if err := dispatch(t.Context(), []string{"report", run}, &fromRun); err != nil {
		t.Fatal(err)
	}
	if err := dispatch(t.Context(), []string{"report", path}, &fromKept); err != nil {
		t.Fatal(err)
	}
	if fromRun.String() != fromKept.String() {
		t.Errorf("the kept file reads\n%s\nand the run\n%s", fromKept.String(), fromRun.String())
	}
}

// A name must be lowercase letters, digits, dots and dashes, starting with
// a letter or a digit.
func TestKeepRefusesABadName(t *testing.T) {
	run := writeRun(t, trialOf(trialSpec{task: "t", trial: 1, pass: true, requests: 4, cost: 1, edits: 2}))
	for _, name := range []string{"Base", "../x", ".hidden", "a b", ""} {
		if err := dispatch(t.Context(), []string{"keep", "--dir", t.TempDir(), run, name}, &strings.Builder{}); err == nil {
			t.Errorf("the name %q was kept", name)
		}
	}
}
