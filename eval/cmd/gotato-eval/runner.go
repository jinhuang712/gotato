package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/eval/adapter"
	"github.com/jinhuang712/gotato/eval/internal/program"
	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// The files a trial keeps beside its raw output: what its check printed, and
// the Agent's last text, for the check to read.
const (
	checkFile = "check.txt"
	finalFile = "final.txt"
)

// finalEnv names, in a task's check, the file that holds the Agent's last
// text, for a task whose answer is what the Agent says.
const finalEnv = "EVAL_FINAL"

// checkLimit is how long a task's check may run, and checkGrace how long one
// that is stopped there has to end by itself.
const (
	checkLimit = 2 * time.Minute
	checkGrace = time.Second
)

// The runes kept of what a program printed: of a check in the record of its
// trial, and of any in a line of the log.
const (
	maxCheckOutput = 2000
	maxSaid        = 300
)

// runner plays the trials of one run.
type runner struct {
	adapter adapter.Adapter
	run     *run
	// env is the setting every trial of the run records, the model and its
	// effort among it.
	env        trace.Env
	checkLimit time.Duration
}

// priced is the model the runner plays on, with its rates.
func (r *runner) priced() pricedModel {
	m := pricedModel{name: r.env.Model}
	if r.env.Rates != nil {
		m.rates = *r.env.Rates
	}
	return m
}

// signsIn reports whether the runner's model is reached through a sign-in.
func (r *runner) signsIn() bool { return adapter.SignsIn(r.env.Model) }

// unansweredError is a trial in which the model answered no request, so that
// it says nothing about the agent: why, as the agent said it.
type unansweredError struct{ why string }

func (e unansweredError) Error() string { return "no answer from the model: " + e.why }

// trial plays one trial: a fresh workspace, the agent, the check, and the
// readings. A ctx that ends before the check does gives its error, since a
// trial stopped half way says nothing about the agent.
func (r *runner) trial(ctx context.Context, t task.Task, n int) (trial, error) {
	name := fmt.Sprintf("%s-%d", t.ID, n)
	outDir := filepath.Join(r.run.path, name)
	if err := os.MkdirAll(outDir, dirMode); err != nil {
		return trial{}, err
	}
	workspace, err := newWorkspace(t)
	if err != nil {
		return trial{}, err
	}
	defer func() { _ = os.RemoveAll(workspace) }()
	tr, err := r.runAgent(ctx, t, workspace, outDir)
	if err != nil {
		return trial{}, fmt.Errorf("%s: %w", t.ID, err)
	}
	verdict := r.check(ctx, t, workspace, outDir, tr.Final.Text)
	if err := ctx.Err(); err != nil {
		return trial{}, err
	}
	return trial{
		Task: t.ID, Trial: n, Dir: name, CheckOutput: cut(withoutPaths(verdict.Output, t, workspace), maxCheckOutput),
		Metrics: metrics.Of(tr, verdict, t.Counts), Trace: tr,
	}, nil
}

// runAgent runs the agent on the task's prompts and returns its trace, with
// the run's setting.
func (r *runner) runAgent(ctx context.Context, t task.Task, workspace, outDir string) (trace.Trace, error) {
	env := r.env
	env.Date, env.Agent = time.Now().Format(time.RFC3339), r.adapter.Name()
	res, err := r.adapter.Run(ctx, adapter.Job{
		Prompts: t.Prompts, Dir: workspace, OutDir: outDir,
		Model: env.Model, Effort: env.Effort, Limit: t.Limit(),
		SoftCeilingTokens: t.SoftCeilingTokens, MCPConfig: t.MCPConfig(),
	})
	if err != nil {
		return trace.Trace{}, err
	}
	tr := res.Trace
	if len(tr.Requests) == 0 {
		return trace.Trace{}, unansweredError{why: cmp.Or(cut(res.Stderr, maxSaid), "the agent did not say why")}
	}
	tr.Env = env
	priceSubagents(tr.Calls, env.Model, catalog.Embedded())
	return tr, nil
}

// priceSubagents gives each sub-agent that ran on another model than the
// trial's the rates of its own, where the catalog has them.
func priceSubagents(calls []trace.Call, model string, cat catalog.Catalog) {
	for _, c := range calls {
		s := c.Subagent
		if s == nil || s.Model == "" || s.Model == model {
			continue
		}
		if rates, err := ratesOf(cat, s.Model); err == nil {
			s.Rates = &rates
		}
	}
}

// check runs the task's check.sh in the workspace, with the Agent's last text
// in the file finalEnv names, and keeps its output beside the raw output. The
// trial passes when it exits 0. At the limit the check ends with everything it
// started, and the output of the Verdict says so.
func (r *runner) check(ctx context.Context, t task.Task, workspace, outDir, final string) metrics.Verdict {
	finalPath, err := filepath.Abs(filepath.Join(outDir, finalFile))
	if err == nil {
		err = os.WriteFile(finalPath, []byte(final), fileMode)
	}
	// [DATA-LOSS] a check that cannot be given the last text fails, rather than read the text of another trial.
	if err != nil {
		return metrics.Verdict{Output: "the check did not run: " + err.Error()}
	}
	// The check prints into the file itself, so a process that holds its output
	// open is not waited for.
	outputPath := filepath.Join(outDir, checkFile)
	output, err := os.Create(outputPath)
	if err != nil {
		return metrics.Verdict{Output: "the check did not run: " + err.Error()}
	}
	limited, cancel := context.WithTimeout(ctx, r.checkLimit)
	defer cancel()
	cmd := program.New(limited, checkGrace, "/bin/sh", t.Check())
	cmd.Dir, cmd.Stdout, cmd.Stderr = workspace, output, output
	cmd.Env = append(os.Environ(), finalEnv+"="+finalPath)
	err = cmd.Run()
	_ = output.Close()
	said, _ := os.ReadFile(outputPath)
	if err != nil && limited.Err() != nil {
		said = fmt.Appendf(said, "\nthe check ran out of time after %s", r.checkLimit)
	}
	return metrics.Verdict{Pass: err == nil, Output: string(said)}
}

// withoutPaths is what a check of t printed, with the folders of this machine
// named by what they are, so that a record in Git tells nothing of where it was
// made.
func withoutPaths(output string, t task.Task, workspace string) string {
	return strings.NewReplacer(workspace, "<workspace>", t.Dir(), "<task>").Replace(output)
}

// note is the line the log holds of a trial: its verdict, its cost, its calls,
// whether it ran out of time and, of one that failed, what the check said.
func (t trial) note() string {
	verdict, said := "FAIL", ""
	if t.Metrics.Pass {
		verdict = "pass"
	} else if t.CheckOutput != "" {
		said = "  " + cut(strings.Join(strings.Fields(t.CheckOutput), " "), maxSaid)
	}
	spent := "cost not reported"
	if t.Metrics.CostUSD != nil {
		spent = cost(*t.Metrics.CostUSD)
	}
	spent += unpriced(t.Metrics.UnpricedRequests, "request") + unpriced(t.Metrics.UnpricedSubagents, "sub-agent")
	stopped := ""
	if t.Trace.Process.TimedOut {
		stopped = ", stopped at its time limit"
	}
	return fmt.Sprintf("%s  %s  %d calls%s%s", verdict, spent, t.Metrics.ToolCalls, stopped, said)
}

// unpriced says how many of a thing a trial's cost leaves out, or nothing when
// it leaves out none.
func unpriced(n int, thing string) string {
	switch n {
	case 0:
		return ""
	case 1:
		return " and 1 " + thing + " of unknown cost"
	}
	return fmt.Sprintf(" and %d %ss of unknown cost", n, thing)
}
