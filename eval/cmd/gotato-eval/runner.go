package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// trialsFile is the file of a run that holds one JSON line per trial.
const trialsFile = "trials.jsonl"

// checkFileName is where a trial's check output is kept, beside its raw
// output.
const checkFileName = "check.txt"

// finalFileName is where a trial's last text is kept, beside its raw output,
// for its check to read.
const finalFileName = "final.txt"

// finalEnv names, in a task's check, the file that holds the Agent's last
// text, for a task whose answer is what the Agent says.
const finalEnv = "EVAL_FINAL"

// checkLimit is how long a task's check may run.
const checkLimit = 2 * time.Minute

// limitGrace is how long past its limit a trial may run before the runner
// stops waiting on its adapter, which stops the agent at the limit itself.
const limitGrace = 30 * time.Second

// The modes of the folders and files a run writes.
const (
	dirMode  = 0o755
	fileMode = 0o644
)

// runsDir is the folder, from the repository's root, that records every
// run's trials, stripped, so a reading stays with the change it was taken
// for; a run's raw output stays in eval/results, which Git ignores.
const runsDir = "eval/runs"

// errCostCap is a run that stopped at its --max-cost.
var errCostCap = errors.New("the run stopped at its --max-cost")

// runner plays trials and appends their lines to the run's trials.jsonl.
type runner struct {
	adapter       adapter.Adapter
	dir           string
	model, effort string
	trials        int
	maxCost       float64
	// env is what every trial's trace records of its setting.
	env        trace.Env
	log        io.Writer
	checkLimit time.Duration
	grace      time.Duration
	// record is the file each trial's line is appended to, stripped, and
	// shared the folder of the tasks it records: a private task's line is
	// not recorded. An empty record records nothing.
	record, shared string

	spent float64
}

// line is one trial, as a line of trials.jsonl.
type line struct {
	Task  string `json:"task"`
	Trial int    `json:"trial"`
	// Dir is the folder of the trial's raw output, under the run's folder;
	// a kept line has none.
	Dir     string         `json:"dir,omitempty"`
	Metrics metrics.Result `json:"metrics"`
	Trace   trace.Trace    `json:"trace"`
}

// runAll plays every trial of tasks, as many at once as the machine and the
// cap allow. It starts no trial once the cost so far, with the estimated cost
// of the trials running, reaches the cap, and then says so and returns
// errCostCap.
func (r *runner) runAll(ctx context.Context, tasks []task.Task) error {
	all := turnsOf(tasks, r.trials, []*runner{r})
	if err := newPool(r.maxCost, r.log, nil).play(ctx, all); err != nil {
		return err
	}
	fmt.Fprintf(r.log, "%d trials, $%.4f, in %s\n", len(all), r.spent, filepath.Join(r.dir, trialsFile))
	return nil
}

// note adds a trial's cost to the run's and prints a line about it, after
// the run's variant when it has one.
func (r *runner) note(l line) {
	verdict := "FAIL"
	if l.Metrics.Pass {
		verdict = "pass"
	}
	cost := "cost not reported"
	if l.Metrics.CostUSD != nil {
		r.spent += *l.Metrics.CostUSD
		cost = fmt.Sprintf("$%.4f", *l.Metrics.CostUSD)
	}
	switch n := l.Metrics.UnpricedSubagents; {
	case n == 1:
		cost += " and 1 sub-agent of unknown cost"
	case n > 1:
		cost += fmt.Sprintf(" and %d sub-agents of unknown cost", n)
	}
	if r.env.Variant != "" {
		fmt.Fprintf(r.log, "%s ", r.env.Variant)
	}
	fmt.Fprintf(r.log, "%s #%d  %s  %s  %d calls\n", l.Task, l.Trial, verdict, cost, l.Metrics.ToolCalls)
}

// trial plays one trial: a fresh workspace, the agent, the check, and the
// readings.
func (r *runner) trial(ctx context.Context, t task.Task, n int) (line, error) {
	name := fmt.Sprintf("%s-%d", t.ID, n)
	outDir := filepath.Join(r.dir, name)
	if err := os.MkdirAll(outDir, dirMode); err != nil {
		return line{}, err
	}
	workspace, err := newWorkspace(t)
	if err != nil {
		return line{}, err
	}
	defer func() { _ = os.RemoveAll(workspace) }()
	tr, err := r.play(ctx, t, workspace, outDir)
	if err != nil {
		return line{}, err
	}
	pass, said := r.check(ctx, t, workspace, outDir, tr.Final.Text)
	l := line{Task: t.ID, Trial: n, Dir: name, Metrics: metrics.Of(tr, pass, t.Counts), Trace: tr}
	l.Metrics.Score = metrics.Score(said)
	return l, nil
}

// keep appends a trial of t to trials.jsonl, and to the run's record when t
// is one of the shared tasks.
func (r *runner) keep(t task.Task, l line) error {
	if err := appendLine(filepath.Join(r.dir, trialsFile), l); err != nil {
		return err
	}
	if r.record == "" || filepath.Dir(t.Dir()) != r.shared {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.record), dirMode); err != nil {
		return err
	}
	return appendLine(r.record, stripped(l))
}

// play runs the agent on the task's prompts and returns its trace, with the
// run's setting. A trial the adapter returned from past its limit is marked
// as stopped at it.
func (r *runner) play(ctx context.Context, t task.Task, workspace, outDir string) (trace.Trace, error) {
	date := time.Now().Format(time.RFC3339)
	ctx, cancel := context.WithTimeout(ctx, t.Limit()+r.grace)
	defer cancel()
	job := adapter.Job{
		Prompts: t.Prompts, Dir: workspace, OutDir: outDir,
		Model: r.model, Effort: r.effort, Limit: t.Limit(),
		SoftCeilingTokens: t.SoftCeilingTokens, MCPConfig: t.MCPConfig(),
	}
	res, err := r.adapter.Run(ctx, job)
	if err != nil {
		return trace.Trace{}, fmt.Errorf("%s: %w", t.ID, err)
	}
	tr := res.Trace
	if ctx.Err() != nil {
		tr.Process.TimedOut = true
	}
	agent := orDefault(tr.Env.Agent, r.adapter.Name())
	tr.Env = r.env
	tr.Env.Date, tr.Env.Agent, tr.Env.Model, tr.Env.Effort = date, agent, r.model, r.effort
	priceSubagents(tr.Calls, r.model, catalog.Embedded())
	return tr, nil
}

// priceSubagents gives each sub-agent that ran on another model than the
// trial's the rates of its own.
func priceSubagents(calls []trace.Call, model string, cat catalog.Catalog) {
	for _, c := range calls {
		if s := c.Subagent; s != nil && s.Model != "" && s.Model != model {
			s.Rates = ratesOrNone(cat, s.Model)
		}
	}
}

// check runs the task's check.sh in the workspace, with the Agent's last
// text in the file finalEnv names, its output kept beside the raw output, and
// reports whether it exited 0, with what it printed.
func (r *runner) check(ctx context.Context, t task.Task, workspace, outDir, final string) (pass bool, said string) {
	ctx, cancel := context.WithTimeout(ctx, r.checkLimit)
	defer cancel()
	finalPath, err := filepath.Abs(filepath.Join(outDir, finalFileName))
	// [DATA-LOSS] a check that cannot be given the last text fails, rather than read the text of another trial.
	if err != nil || os.WriteFile(finalPath, []byte(final), fileMode) != nil {
		return false, ""
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", t.Check())
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), finalEnv+"="+finalPath)
	output, err := cmd.CombinedOutput()
	_ = os.WriteFile(filepath.Join(outDir, checkFileName), output, fileMode)
	return err == nil, string(output)
}

// appendLine appends v to path as one line of JSON.
func appendLine(path string, v any) (err error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = f.Write(append(raw, '\n'))
	return err
}
