package adapter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBinary writes a shell script that stands in for the harness CLI.
func fakeBinary(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gotato")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// fixturePath is the absolute path of a testdata file.
func fixturePath(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(name)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// The adapter runs a command that takes no flags in the workspace with no
// arguments, the prompts in the file GOTATO_PROMPTS names and the model and
// effort in its environment, keeps its raw output, and reads its Events into a
// trace with the process's wall time and peak memory.
func TestGotatoRunsTheCommandAndReadsItsEvents(t *testing.T) {
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	bin := fakeBinary(t, `cat "$EVENTS_FIXTURE"; echo "$PWD|$#$(cat "$GOTATO_PROMPTS")|$GOTATO_MODEL|$GOTATO_EFFORT" >&2`)
	workspace, out := t.TempDir(), t.TempDir()
	job := Job{Prompts: []string{"do it", "then this"}, Dir: workspace, OutDir: out, Model: "p/m", Effort: "low", Limit: time.Minute}

	res, err := (&Gotato{Binary: bin}).Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.ReadFile(filepath.Join(out, stderrFile))
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(workspace)
	const saw = `|0["do it","then this"]|p/m|low`
	if got := strings.TrimSpace(string(stderr)); got != resolved+saw && got != workspace+saw {
		t.Errorf("the command saw %q", got)
	}
	tr := res.Trace
	if len(tr.Calls) != 4 || tr.Env.Agent != gotatoName || tr.Env.Model != "p/m" || tr.Process.TimedOut {
		t.Errorf("trace: %d calls, env %+v, timed out %v", len(tr.Calls), tr.Env, tr.Process.TimedOut)
	}
	if tr.Process.WallSeconds == nil || tr.Process.PeakRSSBytes == nil || *tr.Process.PeakRSSBytes <= 0 {
		t.Errorf("process = %+v, want its wall time and peak memory", tr.Process)
	}
	if len(res.Files) != 3 {
		t.Errorf("files = %v", res.Files)
	}
}

// A command still running at the limit is interrupted, and the trace says
// it was stopped there.
func TestGotatoStopsTheCommandAtTheLimit(t *testing.T) {
	// As a command with no flags: it refuses to run with no prompt, and waits for the one it is given.
	bin := fakeBinary(t, `[ -n "$GOTATO_PROMPTS" ] || exit 1; exec sleep 30`)
	t.Setenv(promptsVariable, "")
	job := Job{Prompts: []string{"wait"}, Dir: t.TempDir(), OutDir: t.TempDir(), Limit: 200 * time.Millisecond}
	start := time.Now()
	res, err := (&Gotato{Binary: bin}).Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Trace.Process.TimedOut {
		t.Error("the trace does not say the trial was stopped at its limit")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the command was stopped after %s", took)
	}
	if len(res.Trace.Requests) != 0 || res.Trace.Final.Status != "" {
		t.Errorf("a command that printed nothing gave %+v", res.Trace)
	}
}

// A command that cannot be started is an error, not a trace.
func TestGotatoReportsACommandThatCannotStart(t *testing.T) {
	job := Job{Prompts: []string{"x"}, Dir: t.TempDir(), OutDir: t.TempDir(), Limit: time.Second}
	if _, err := (&Gotato{Binary: filepath.Join(t.TempDir(), "missing")}).Run(context.Background(), job); err == nil {
		t.Error("no error for a command that does not exist")
	}
}

func TestBuildGotatoPrefersTheCurrentCommandAndBuildsAnOldBase(t *testing.T) {
	for _, current := range []bool{true, false} {
		harness := t.TempDir()
		if err := os.WriteFile(filepath.Join(harness, "go.mod"), []byte("module example.test/harness\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		writeBuildCommand(t, harness, "gotato-run")
		want := "gotato-run"
		if current {
			writeBuildCommand(t, harness, "gotato")
			want = "gotato"
		}
		binary, err := BuildGotato(t.Context(), harness, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if got := filepath.Base(binary); got != "gotato" {
			t.Errorf("built executable %q, want gotato", got)
		}
		output, err := exec.CommandContext(t.Context(), binary).CombinedOutput()
		if err != nil || string(output) != want {
			t.Errorf("built command prints %q, %v, want %q", output, err, want)
		}
	}
}

func writeBuildCommand(t *testing.T, harness, name string) {
	t.Helper()
	dir := filepath.Join(harness, "cmd", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	source := `package main; func main() { print("` + name + `") }`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}
