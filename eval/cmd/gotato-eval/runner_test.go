package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// stubAdapter stands in for an agent: it writes solved into the workspace
// when set, ends with the text final, reports one request of fixed tokens,
// and when block is set works until its limit or its context ends.
type stubAdapter struct {
	solved string
	final  string
	block  bool
	runs   atomic.Int32
}

func (s *stubAdapter) Name() string { return "stub" }

func (s *stubAdapter) Run(ctx context.Context, job adapter.Job) (adapter.Result, error) {
	s.runs.Add(1)
	var process trace.Process
	if s.block {
		select {
		case <-ctx.Done():
			return adapter.Result{}, ctx.Err()
		case <-time.After(job.Limit):
			process.TimedOut = true
		}
	}
	if s.solved != "" {
		if err := os.WriteFile(filepath.Join(job.Dir, "answer.txt"), []byte(s.solved), 0o644); err != nil {
			return adapter.Result{}, err
		}
	}
	in, out := uint64(1_000_000), uint64(0)
	tr := trace.Trace{
		Requests: []trace.Request{{InputTokens: &in, OutputTokens: &out}},
		Final:    trace.Final{Text: s.final, Status: trace.StatusCompleted},
		Process:  process,
	}
	return adapter.Result{Trace: tr}, nil
}

// stubTask writes a task whose check passes when answer.txt says "42".
func stubTask(t *testing.T, root, id string) task.Task {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := `{"id":"` + id + `","purpose":"p","suites":["smoke"],"limit_seconds":1,"prompts":["answer"]}`
	if err := os.WriteFile(filepath.Join(dir, "task.json"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "check.sh"), []byte(`test "$(cat answer.txt)" = 42`+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tk, err := task.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// testRunner is a runner over a stub, at $1 per million input tokens.
func testRunner(t *testing.T, a adapter.Adapter, maxCost float64) (*runner, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	rates := catalog.Rates{Input: 1}
	return &runner{
		adapter: a, dir: t.TempDir(), model: "p/m", trials: 1, maxCost: maxCost,
		env: trace.Env{Rates: &rates}, log: &log, checkLimit: time.Minute,
	}, &log
}

// A trial passes when its check passes in the workspace the agent worked in,
// and fails, as a false completion, when the Run completed and the check did
// not; each trial is a line of trials.jsonl with its cost.
func TestTrialsPassOrFailByTheCheck(t *testing.T) {
	root := t.TempDir()
	tk := stubTask(t, root, "answer")
	for _, solved := range []string{"42", "41"} {
		r, _ := testRunner(t, &stubAdapter{solved: solved}, 10)
		if err := r.runAll(context.Background(), []task.Task{tk}); err != nil {
			t.Fatal(err)
		}
		lines, err := readLines(filepath.Join(r.dir, trialsFile))
		if err != nil || len(lines) != 1 {
			t.Fatalf("lines = %v, %v", lines, err)
		}
		m := lines[0].Metrics
		if m.Pass != (solved == "42") || m.FalseCompletion == m.Pass {
			t.Errorf("answer %s: pass %v, false completion %v", solved, m.Pass, m.FalseCompletion)
		}
		if m.CostUSD == nil || *m.CostUSD != 1 || lines[0].Trace.Env.Model != "p/m" {
			t.Errorf("answer %s: cost %v, env %+v", solved, m.CostUSD, lines[0].Trace.Env)
		}
	}
}

// A run records each trial of a shared task, stripped, in its record file,
// and a private task's trial in its own folder alone.
func TestARunRecordsTheTrialsOfSharedTasks(t *testing.T) {
	shared := t.TempDir()
	public, private := stubTask(t, shared, "public"), stubTask(t, t.TempDir(), "private")
	r, _ := testRunner(t, &stubAdapter{solved: "42"}, 10)
	r.record, r.shared = filepath.Join(t.TempDir(), "runs", "run.jsonl"), shared
	if err := r.runAll(context.Background(), []task.Task{public, private}); err != nil {
		t.Fatal(err)
	}
	recorded, err := readLines(r.record)
	if err != nil || len(recorded) != 1 || recorded[0].Task != "public" {
		t.Fatalf("recorded %v, %v; want the trial of public alone", recorded, err)
	}
	if l := recorded[0]; l.Dir != "" || l.Trace.Final.Text != "" || l.Metrics.CostUSD == nil {
		t.Errorf("the recorded line is not stripped, or lost its readings: %+v", l)
	}
	if all, _ := readLines(filepath.Join(r.dir, trialsFile)); len(all) != 2 {
		t.Errorf("the run's own folder holds %d trials, want 2", len(all))
	}
}

// A check reads the Agent's last text in the file EVAL_FINAL names, which is
// kept beside the trial's raw output.
func TestACheckReadsTheLastText(t *testing.T) {
	tk := stubTask(t, t.TempDir(), "said")
	if err := os.WriteFile(tk.Check(), []byte(`tail -n 1 "$EVAL_FINAL" | grep -qx 'ANSWER: 42'`+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, final := range []string{"It is in b.py.\nANSWER: 42", "ANSWER: 41"} {
		r, _ := testRunner(t, &stubAdapter{final: final}, 10)
		l, err := r.trial(context.Background(), tk, 1)
		if err != nil {
			t.Fatal(err)
		}
		if l.Metrics.Pass != strings.HasSuffix(final, "42") {
			t.Errorf("final %q: pass %v", final, l.Metrics.Pass)
		}
		if kept, err := os.ReadFile(filepath.Join(r.dir, l.Dir, finalFileName)); err != nil || string(kept) != final {
			t.Errorf("kept %q, %v", kept, err)
		}
	}
}

// A check that prints how many of its answers are right gives the trial a
// score, whether it passes or not, and one that prints none gives no score.
func TestACheckThatCountsGivesAScore(t *testing.T) {
	tk := stubTask(t, t.TempDir(), "counted")
	for script, want := range map[string]float64{
		`echo "score: 3/4"; exit 1`: 0.75,
		`echo "score: 4/4"`:         1,
		`echo "3 of 4 right"`:       -1,
	} {
		if err := os.WriteFile(tk.Check(), []byte(script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		r, _ := testRunner(t, &stubAdapter{final: "done"}, 10)
		l, err := r.trial(context.Background(), tk, 1)
		if err != nil {
			t.Fatal(err)
		}
		switch got := l.Metrics.Score; {
		case want < 0 && got != nil:
			t.Errorf("%s: score %v, want none", script, *got)
		case want >= 0 && (got == nil || *got != want):
			t.Errorf("%s: score %v, want %v", script, got, want)
		}
		if l.Metrics.Pass != !strings.Contains(script, "exit 1") {
			t.Errorf("%s: pass %v", script, l.Metrics.Pass)
		}
	}
}

// The run starts no trial once the cost so far reaches its cap, says so,
// and returns an error.
func TestTheRunStopsAtItsMaxCost(t *testing.T) {
	root := t.TempDir()
	tasks := []task.Task{stubTask(t, root, "a"), stubTask(t, root, "b"), stubTask(t, root, "c")}
	stub := &stubAdapter{solved: "42"}
	r, log := testRunner(t, stub, 1.5)
	err := r.runAll(context.Background(), tasks)
	if !errors.Is(err, errCostCap) {
		t.Fatalf("err = %v, want the cost cap", err)
	}
	if stub.runs.Load() != 2 {
		t.Errorf("trials run = %d, want 2: the second reaches the cap", stub.runs.Load())
	}
	if !strings.Contains(log.String(), "1 of 3 trials not started") {
		t.Errorf("the log does not say what was not started:\n%s", log)
	}
}

// The line of a trial says how many of its sub-agents its cost leaves out.
func TestTheLineOfATrialNamesWhatItsCostLeavesOut(t *testing.T) {
	for unpriced, want := range map[int]string{
		0: "$0.0100  0 calls", 1: "$0.0100 and 1 sub-agent of unknown cost  0 calls", 2: "$0.0100 and 2 sub-agents of unknown cost  0 calls",
	} {
		r, log := testRunner(t, &stubAdapter{}, 1)
		r.note(line{Task: "a", Trial: 1, Metrics: metrics.Result{Pass: true, CostUSD: new(0.01), UnpricedSubagents: unpriced}})
		if !strings.Contains(log.String(), want) {
			t.Errorf("with %d of unknown cost the line is %q, want it to hold %q", unpriced, log, want)
		}
	}
}

// A run that is interrupted while an agent works, or while a check runs,
// says so, and leaves no trial of what it stopped.
func TestAnInterruptedTrialIsNoTrial(t *testing.T) {
	for name, slowCheck := range map[string]bool{"the agent works": false, "the check runs": true} {
		tk := stubTask(t, t.TempDir(), "a")
		stub := &stubAdapter{solved: "42", block: !slowCheck}
		if slowCheck {
			if err := os.WriteFile(tk.Check(), []byte("exec sleep 30\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		r, _ := testRunner(t, stub, 10)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)
		if err := r.runAll(ctx, []task.Task{tk}); !errors.Is(err, context.Canceled) {
			t.Errorf("interrupted while %s: %v, want the context's error", name, err)
		}
		if lines, err := readLines(filepath.Join(r.dir, trialsFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("interrupted while %s: %d trials are kept, %v; want none", name, len(lines), err)
		}
	}
}

// A trial whose agent is still running past its limit is ended and marked
// as stopped there, and its check still decides it.
func TestATrialPastItsLimitIsMarked(t *testing.T) {
	tk := stubTask(t, t.TempDir(), "slow")
	r, _ := testRunner(t, &stubAdapter{block: true}, 10)
	start := time.Now()
	l, err := r.trial(context.Background(), tk, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !l.Trace.Process.TimedOut || l.Metrics.Pass {
		t.Errorf("timed out %v, pass %v", l.Trace.Process.TimedOut, l.Metrics.Pass)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the trial took %s", took)
	}
}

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

// report reads a run back as a table per task with totals, and as JSON.
func TestReportReadsARun(t *testing.T) {
	root := t.TempDir()
	r, _ := testRunner(t, &stubAdapter{solved: "42"}, 10)
	r.trials = 2
	if err := r.runAll(context.Background(), []task.Task{stubTask(t, root, "a")}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := reportCommand([]string{r.dir}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "total") || !strings.Contains(out.String(), "$2.0000") {
		t.Errorf("report:\n%s", out.String())
	}
	out.Reset()
	if err := reportCommand([]string{r.dir, "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"passes": 2`) {
		t.Errorf("JSON report:\n%s", out.String())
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

	var privateOut bytes.Buffer
	r, err := runFlags{out: filepath.Join(t.TempDir(), "priv"), gotato: bin}.newRunner(t.Context(), root, []task.Task{privateTask}, catalog.Rates{}, &privateOut)
	if err != nil {
		t.Fatal(err)
	}
	if r.record != "" {
		t.Fatalf("private run record=%q, want empty", r.record)
	}

	var sharedOut bytes.Buffer
	r2, err := runFlags{out: filepath.Join(t.TempDir(), "pub"), gotato: bin}.newRunner(t.Context(), root, []task.Task{sharedTask}, catalog.Rates{}, &sharedOut)
	if err != nil {
		t.Fatal(err)
	}
	wantRecord := filepath.Join(root, runsDir, "pub.jsonl")
	if r2.record != wantRecord {
		t.Fatalf("shared run record=%q, want %q", r2.record, wantRecord)
	}
}
