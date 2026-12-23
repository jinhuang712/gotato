package adapter

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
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

// gotato is built both where harness/cmd is a module of its own and where the
// harness's module holds the command, as in the base of an older change.
func TestBuildGotatoInEitherModuleLayout(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	cases := []struct {
		name    string
		modules []string
	}{
		{"the harness holds the command", []string{"."}},
		{"the commands are a module", []string{".", "cmd"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			harness := t.TempDir()
			command := filepath.Join(harness, "cmd", "gotato")
			if err := os.MkdirAll(command, 0o700); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{filepath.Join(command, "main.go"): "package main\n\nfunc main() { print(\"built\") }\n"}
			for _, m := range c.modules {
				files[filepath.Join(harness, m, "go.mod")] = "module " + path.Join("example.test/harness", m) + "\n\ngo 1.27\n"
			}
			for name, text := range files {
				if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			bin, err := BuildGotato(t.Context(), harness, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := exec.CommandContext(t.Context(), bin).CombinedOutput(); err != nil || string(got) != "built" {
				t.Errorf("the command printed %q, %v", got, err)
			}
		})
	}
}

// The adapter invokes the CLI once in the workspace, keeps the raw output,
// and reads its Events into a trace with the process's wall time and peak memory.
func TestGotatoRunsTheCommandAndReadsItsEvents(t *testing.T) {
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	bin := fakeBinary(t, `printf '%s\n' "$PWD|$*" >> "$INVOCATIONS"
cat "$EVENTS_FIXTURE"
echo 'the command diagnostic' >&2`)
	workspace, out := t.TempDir(), t.TempDir()
	log := filepath.Join(out, "invocations")
	t.Setenv("INVOCATIONS", log)
	job := Job{Prompts: []string{"do it", "then this"}, Dir: workspace, OutDir: out, Model: "p/m", Effort: "low", Limit: time.Minute}

	res, err := (&Gotato{Binary: bin}).Run(t.Context(), job)
	if err != nil {
		t.Fatal(err)
	}
	invocations, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	promptsPath := filepath.Join(out, promptsFile)
	dir, args, _ := strings.Cut(strings.TrimSuffix(string(invocations), "\n"), "|")
	want := "--temporary --json --model p/m --effort low --prompts " + promptsPath
	resolved, _ := filepath.EvalSymlinks(workspace)
	if (dir != workspace && dir != resolved) || args != want {
		t.Errorf("invocations = %q, want one command in %s with %q", invocations, workspace, want)
	}
	if got, err := os.ReadFile(promptsPath); err != nil || string(got) != `["do it","then this"]` {
		t.Errorf("prompts file = %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(out, stderrFile)); err != nil || string(got) != "the command diagnostic\n" {
		t.Errorf("stderr = %q, %v", got, err)
	}
	tr := res.Trace
	if len(tr.Calls) != 4 || tr.Env.Agent != gotatoName || tr.Env.Model != "p/m" || tr.Env.Effort != "low" || tr.Process.TimedOut {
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
	bin := fakeBinary(t, `[ "$1" = "--temporary" ] || exit 2; exec sleep 30`)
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

// A caller that ends while the command runs gets its context's error and no
// trace, since the agent was not stopped at its limit.
func TestGotatoReturnsTheErrorOfACallerThatEnds(t *testing.T) {
	bin := fakeBinary(t, `exec sleep 30`)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	job := Job{Prompts: []string{"wait"}, Dir: t.TempDir(), OutDir: t.TempDir(), Limit: time.Minute}
	if res, err := (&Gotato{Binary: bin}).Run(ctx, job); !errors.Is(err, context.Canceled) {
		t.Errorf("an interrupted run gave %+v, %v; want the context's error", res, err)
	}
}

// A command that cannot be started is an error, not a trace.
func TestGotatoReportsACommandThatCannotStart(t *testing.T) {
	job := Job{Prompts: []string{"x"}, Dir: t.TempDir(), OutDir: t.TempDir(), Limit: time.Second}
	if _, err := (&Gotato{Binary: filepath.Join(t.TempDir(), "missing")}).Run(context.Background(), job); err == nil {
		t.Error("no error for a command that does not exist")
	}
}

// Empty model and effort settings use the command's defaults.
func TestGotatoLeavesOutAnEmptyModelAndEffort(t *testing.T) {
	bin := fakeBinary(t, `printf '%s\n' "$*" >&2`)
	out := t.TempDir()
	job := Job{Prompts: []string{"x"}, Dir: t.TempDir(), OutDir: out, Limit: time.Minute}
	if _, err := (&Gotato{Binary: bin}).Run(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	want := "--temporary --json --prompts " + filepath.Join(out, promptsFile) + "\n"
	if got, err := os.ReadFile(filepath.Join(out, stderrFile)); err != nil || string(got) != want {
		t.Errorf("the command's arguments were %q, %v, want %q", got, err, want)
	}
}

// The prompt file belongs to the caller's output directory. The subprocess
// reads it after changing to the task workspace.
func TestGotatoRelativeOutputDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("results", 0o700); err != nil {
		t.Fatal(err)
	}
	bin := fakeBinary(t, `cat "$4" >&2`)
	job := Job{Prompts: []string{"hello"}, Dir: t.TempDir(), OutDir: "results", Limit: time.Minute}
	if _, err := (&Gotato{Binary: bin}).Run(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join("results", stderrFile)); err != nil || string(data) != `["hello"]` {
		t.Fatalf("%q (%v)", data, err)
	}
}

func TestGotatoPassesNoSubagentsFlag(t *testing.T) {
	bin := fakeBinary(t, `printf '%s\n' "$*" >&2`)
	out := t.TempDir()
	job := Job{Prompts: []string{"x"}, Dir: t.TempDir(), OutDir: out, Limit: time.Minute}
	if _, err := (&Gotato{Binary: bin, NoSubagents: true}).Run(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	want := "--temporary --json --no-subagents --prompts " + filepath.Join(out, promptsFile) + "\n"
	if got, err := os.ReadFile(filepath.Join(out, stderrFile)); err != nil || string(got) != want {
		t.Errorf("arguments = %q, %v, want %q", got, err, want)
	}
}
