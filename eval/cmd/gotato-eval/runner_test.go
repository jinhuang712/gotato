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
	"unicode/utf8"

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
	// silent is what an agent that got no answer from the model says.
	silent string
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
	if s.silent != "" {
		return adapter.Result{Stderr: s.silent}, nil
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
func testRunner(t *testing.T, a adapter.Adapter) *runner {
	t.Helper()
	return &runner{
		adapter: a, run: &run{path: t.TempDir()}, checkLimit: time.Minute,
		env: trace.Env{Model: "p/m", Rates: &catalog.Rates{Input: 1}},
	}
}

// playAll plays each of tasks once with r under maxCost, and returns the log
// and the error of the pool.
func playAll(ctx context.Context, r *runner, maxCost float64, tasks ...task.Task) (string, error) {
	var log bytes.Buffer
	err := newPool(maxCost, &log, &costs{}).play(ctx, slotsOf(tasks, 1, r))
	return log.String(), err
}

// A trial passes when its check passes in the workspace the agent worked in,
// and fails, as a false completion, when the Run completed and the check did
// not; each trial is a line of trials.jsonl with its cost.
func TestTrialsPassOrFailByTheCheck(t *testing.T) {
	root := t.TempDir()
	tk := stubTask(t, root, "answer")
	for _, solved := range []string{"42", "41"} {
		r := testRunner(t, &stubAdapter{solved: solved})
		if _, err := playAll(t.Context(), r, 10, tk); err != nil {
			t.Fatal(err)
		}
		lines, err := readTrials(filepath.Join(r.run.path, trialsFile))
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
	r := testRunner(t, &stubAdapter{solved: "42"})
	r.run.record, r.run.shared = filepath.Join(t.TempDir(), "runs", "run.jsonl"), []string{public.ID}
	if _, err := playAll(t.Context(), r, 10, public, private); err != nil {
		t.Fatal(err)
	}
	recorded, err := readTrials(r.run.record)
	if err != nil || len(recorded) != 1 || recorded[0].Task != "public" {
		t.Fatalf("recorded %v, %v; want the trial of public alone", recorded, err)
	}
	if l := recorded[0]; l.Dir != "" || l.Trace.Final.Text != "" || l.Metrics.CostUSD == nil {
		t.Errorf("the recorded line is not stripped, or lost its readings: %+v", l)
	}
	if all, _ := readTrials(filepath.Join(r.run.path, trialsFile)); len(all) != 2 {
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
		r := testRunner(t, &stubAdapter{final: final})
		l, err := r.trial(context.Background(), tk, 1)
		if err != nil {
			t.Fatal(err)
		}
		if l.Metrics.Pass != strings.HasSuffix(final, "42") {
			t.Errorf("final %q: pass %v", final, l.Metrics.Pass)
		}
		if kept, err := os.ReadFile(filepath.Join(r.run.path, l.Dir, finalFile)); err != nil || string(kept) != final {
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
		r := testRunner(t, &stubAdapter{final: "done"})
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
	log, err := playAll(t.Context(), testRunner(t, stub), 1.5, tasks...)
	if !errors.Is(err, errCostCap) {
		t.Fatalf("err = %v, want the cost cap", err)
	}
	if stub.runs.Load() != 2 {
		t.Errorf("trials run = %d, want 2: the second reaches the cap", stub.runs.Load())
	}
	if !strings.Contains(log, "1 of 3 trials not started") {
		t.Errorf("the log does not say what was not started:\n%s", log)
	}
}

// The line of a trial says how many of its sub-agents its cost leaves out,
// and of one that failed what its check said.
func TestTheLineOfATrial(t *testing.T) {
	cases := []struct {
		trial trial
		want  string
	}{
		{trial{Metrics: metrics.Result{Pass: true, CostUSD: new(0.01)}, CheckOutput: "score: 3/3"}, "pass  $0.0100  0 calls"},
		{trial{Metrics: metrics.Result{Pass: true, CostUSD: new(0.01), UnpricedSubagents: 1}}, "pass  $0.0100 and 1 sub-agent of unknown cost  0 calls"},
		{trial{Metrics: metrics.Result{Pass: true, CostUSD: new(0.01), UnpricedSubagents: 2}}, "pass  $0.0100 and 2 sub-agents of unknown cost  0 calls"},
		{trial{Metrics: metrics.Result{ToolCalls: 4}, CheckOutput: "FAIL: a.fee is 3\nscore: 1/2"}, "FAIL  cost not reported  4 calls  FAIL: a.fee is 3 score: 1/2"},
		{trial{}, "FAIL  cost not reported  0 calls"},
	}
	for _, c := range cases {
		if got := c.trial.note(); got != c.want {
			t.Errorf("the line is %q, want %q", got, c.want)
		}
	}
}

// What a check printed is kept with its trial and in the run's record, cut in
// the middle when it is long, and with no path of this machine.
func TestATrialKeepsWhatItsCheckSaid(t *testing.T) {
	tk := stubTask(t, t.TempDir(), "said")
	script := `echo "FAIL: $PWD/a is 3, by $0"; yes filler | head -n 2000; echo "score: 1/2"; exit 1`
	if err := os.WriteFile(tk.Check(), []byte(script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := testRunner(t, &stubAdapter{})
	r.run.record, r.run.shared = filepath.Join(t.TempDir(), "run.jsonl"), []string{tk.ID}
	if _, err := playAll(t.Context(), r, 10, tk); err != nil {
		t.Fatal(err)
	}
	recorded, err := readTrials(r.run.record)
	if err != nil || len(recorded) != 1 {
		t.Fatalf("recorded %v, %v", recorded, err)
	}
	said := recorded[0].CheckOutput
	if !strings.HasPrefix(said, "FAIL: <workspace>/a is 3, by <task>/check.sh\n") || !strings.HasSuffix(said, "\nscore: 1/2") {
		t.Errorf("the record holds %q", said)
	}
	if n := utf8.RuneCountInString(said); n > maxCheckOutput+len(" … ") {
		t.Errorf("the record holds %d runes of the check", n)
	}
}

// A trial in which the model answered nothing is no trial of the agent: it is
// not kept, the run says why, and the trials after it play.
func TestATrialWithNoAnswerIsNotKept(t *testing.T) {
	tasks := stubTasks(t, "a", "b")
	r := testRunner(t, &stubAdapter{silent: "gotato: model p/m is not offered\n"})
	log, err := playAll(t.Context(), r, 10, tasks...)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.run.trials) != 0 || len(r.run.unanswered) != 2 {
		t.Errorf("the run holds %d trials and %q", len(r.run.trials), r.run.unanswered)
	}
	if err := r.run.noAnswers(); err == nil || !strings.Contains(err.Error(), "2 trials") || !strings.Contains(err.Error(), "not offered") {
		t.Errorf("the run says %v", err)
	}
	if !strings.Contains(log, "b #1  no answer from the model: gotato: model p/m is not offered\n") {
		t.Errorf("the log says\n%s", log)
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
		r := testRunner(t, stub)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(100*time.Millisecond, cancel)
		if _, err := playAll(ctx, r, 10, tk); !errors.Is(err, context.Canceled) {
			t.Errorf("interrupted while %s: %v, want the context's error", name, err)
		}
		if lines, err := readTrials(filepath.Join(r.run.path, trialsFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("interrupted while %s: %d trials are kept, %v; want none", name, len(lines), err)
		}
	}
}

// A trial whose agent is still running past its limit is ended and marked
// as stopped there, and its check still decides it.
func TestATrialPastItsLimitIsMarked(t *testing.T) {
	tk := stubTask(t, t.TempDir(), "slow")
	r := testRunner(t, &stubAdapter{block: true})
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
	r := testRunner(t, &stubAdapter{solved: "42"})
	tk := stubTask(t, t.TempDir(), "a")
	if err := openPool(10, &costs{}).play(t.Context(), slotsOf([]task.Task{tk}, 2, r)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := reportCommand([]string{r.run.path}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "total") || !strings.Contains(out.String(), "$2.0000") {
		t.Errorf("report:\n%s", out.String())
	}
	out.Reset()
	if err := reportCommand([]string{r.run.path, "--json"}, &out); err != nil {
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
