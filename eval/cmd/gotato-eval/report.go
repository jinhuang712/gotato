package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
)

// summary is the readings of a set of trials: one task's, or the run's.
type summary struct {
	Task             string `json:"task,omitempty"`
	Trials           int    `json:"trials"`
	Passes           int    `json:"passes"`
	FalseCompletions int    `json:"false_completions"`
	// WallSeconds is the mean over the trials that report it.
	WallSeconds     *float64 `json:"wall_seconds,omitempty"`
	Requests        int      `json:"requests"`
	ToolCalls       int      `json:"tool_calls"`
	WastedCalls     int      `json:"wasted_calls"`
	ToolErrors      int      `json:"tool_errors"`
	RecoveredErrors int      `json:"recovered_errors"`
	TimedOut        int      `json:"timed_out"`
	CostUSD         *float64 `json:"cost_usd,omitempty"`
	CostPerSuccess  *float64 `json:"cost_per_success,omitempty"`
	CacheHitRate    *float64 `json:"cache_hit_rate,omitempty"`
	// ContextGrowth and ToolResultShare are the means over the trials that
	// report them, and CacheBreaks the sum.
	ContextGrowth   *float64 `json:"context_growth,omitempty"`
	CacheBreaks     *int     `json:"cache_breaks,omitempty"`
	ToolResultShare *float64 `json:"tool_result_share,omitempty"`
	// Counts are the task's counts, summed over its trials.
	Counts map[string]int `json:"counts,omitempty"`
}

// runReport is a run's report: a summary per task and one of all.
type runReport struct {
	Tasks []summary `json:"tasks"`
	Total summary   `json:"total"`
}

// reportCommand is report: it reads a run's trials.jsonl and prints its
// table, or its JSON under --json, and under --html writes the curves of
// its trials to a page.
func reportCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(out)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	page := fs.String("html", "", "also write the curves of the run's trials to this HTML file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("report: name a run's folder")
	}
	dir := fs.Arg(0)
	// The flags may also come after the folder.
	if err := fs.Parse(fs.Args()[1:]); err != nil {
		return err
	}
	lines, err := readLines(filepath.Join(dir, trialsFile))
	if err != nil {
		return err
	}
	rep := summarize(lines)
	if *page != "" {
		if err := writePage(*page, filepath.Base(filepath.Clean(dir)), lines); err != nil {
			return err
		}
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	return printReport(out, rep)
}

// maxTrialLine is the longest line of trials.jsonl read, as a trace holds
// every tool call's arguments.
const maxTrialLine = 256 << 20

// readLines reads the lines of a trials.jsonl.
func readLines(path string) ([]line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var lines []line
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxTrialLine)
	for sc.Scan() {
		var l line
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		lines = append(lines, l)
	}
	return lines, sc.Err()
}

// summarize sums the lines per task, in the order tasks first appear, and
// over all of them.
func summarize(lines []line) runReport {
	order, byTask := groupByTask(lines)
	rep := runReport{Total: summaryOf(lines)}
	for _, id := range order {
		s := summaryOf(byTask[id])
		s.Task = id
		rep.Tasks = append(rep.Tasks, s)
	}
	rep.Total.Counts = nil
	return rep
}

// summaryOf sums a set of trials.
func summaryOf(lines []line) summary {
	s := summary{Trials: len(lines)}
	var results []metrics.Result
	var requests []trace.Request
	var wall []float64
	for _, l := range lines {
		m := l.Metrics
		results = append(results, m)
		requests = append(requests, l.Trace.Requests...)
		s.add(m)
		if l.Trace.Process.TimedOut {
			s.TimedOut++
		}
		if m.WallSeconds != nil {
			wall = append(wall, *m.WallSeconds)
		}
	}
	s.WallSeconds = mean(wall)
	s.CostUSD = totalCost(results)
	s.CostPerSuccess = metrics.CostPerSuccess(results)
	s.CacheHitRate = metrics.CacheHitRate(requests)
	s.addCurves(results)
	return s
}

// addCurves takes the numbers of the trials' curves: the means of the
// growth and the Tool Result share, and the sum of the cache breaks, over
// the trials that report each.
func (s *summary) addCurves(results []metrics.Result) {
	var growth, share []float64
	for _, m := range results {
		if m.ContextGrowth != nil {
			growth = append(growth, *m.ContextGrowth)
		}
		if m.ToolResultShare != nil {
			share = append(share, *m.ToolResultShare)
		}
		if m.CacheBreaks != nil {
			n := valueOf(s.CacheBreaks) + *m.CacheBreaks
			s.CacheBreaks = &n
		}
	}
	s.ContextGrowth, s.ToolResultShare = mean(growth), mean(share)
}

// valueOf is *p, or 0 when p is nil.
func valueOf(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// add sums one trial's readings into s.
func (s *summary) add(m metrics.Result) {
	if m.Pass {
		s.Passes++
	}
	if m.FalseCompletion {
		s.FalseCompletions++
	}
	s.Requests += m.Requests
	s.ToolCalls += m.ToolCalls
	s.WastedCalls += m.WastedCalls
	s.ToolErrors += m.ToolErrors
	s.RecoveredErrors += m.RecoveredErrors
	for name, n := range m.Counts {
		if s.Counts == nil {
			s.Counts = map[string]int{}
		}
		s.Counts[name] += n
	}
}

// totalCost is the sum of the trials' costs, absent when one is.
func totalCost(results []metrics.Result) *float64 {
	total := 0.0
	for _, r := range results {
		if r.CostUSD == nil {
			return nil
		}
		total += *r.CostUSD
	}
	return &total
}

// mean is the mean of xs, absent when there are none.
func mean(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	m := sum / float64(len(xs))
	return &m
}

// printReport prints the report as a table, one row per task and a row of
// totals, with each task's counts under the table.
func printReport(out io.Writer, rep runReport) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tTRIALS\tPASS\tFALSE DONE\tWALL S\tREQUESTS\tCALLS\tWASTED\tERRORS (RECOVERED)\tCOST\tCOST/PASS\tCACHE HIT\tGROWTH/REQ\tCACHE BREAKS\tTOOL SHARE")
	for _, s := range rep.Tasks {
		printRow(w, s.Task, s)
	}
	printRow(w, "total", rep.Total)
	if err := w.Flush(); err != nil {
		return err
	}
	for _, s := range rep.Tasks {
		if len(s.Counts) > 0 {
			fmt.Fprintf(out, "%s: %s\n", s.Task, countsText(s.Counts))
		}
	}
	return nil
}

// printRow prints one row of the table.
func printRow(w io.Writer, name string, s summary) {
	fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%s\t%d\t%d\t%d\t%d (%d)\t%s\t%s\t%s\t%s\t%s\t%s\n",
		name, s.Trials, s.Passes, s.FalseCompletions, decimal(s.WallSeconds, "%.1f"),
		s.Requests, s.ToolCalls, s.WastedCalls, s.ToolErrors, s.RecoveredErrors,
		decimal(s.CostUSD, "$%.4f"), decimal(s.CostPerSuccess, "$%.4f"), percent(s.CacheHitRate),
		decimal(s.ContextGrowth, "%.0f"), count(s.CacheBreaks), percent(s.ToolResultShare))
}

// count formats *n, or notReported when it is absent.
func count(n *int) string {
	if n == nil {
		return notReported
	}
	return fmt.Sprintf("%d", *n)
}

// countsText writes counts as name=n, ordered by name.
func countsText(counts map[string]int) string {
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	slices.Sort(names)
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = fmt.Sprintf("%s=%d", name, counts[name])
	}
	return strings.Join(parts, " ")
}

// notReported is how the table shows a reading that is absent.
const notReported = "-"

// decimal formats *v, or notReported when it is absent.
func decimal(v *float64, format string) string {
	if v == nil {
		return notReported
	}
	return fmt.Sprintf(format, *v)
}

// percent formats a share as a percentage, or notReported.
func percent(v *float64) string {
	if v == nil {
		return notReported
	}
	return fmt.Sprintf("%.0f%%", *v*100)
}

// listCommand is list: it prints every task with its suites and purpose.
func listCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(out)
	tasksDir := fs.String("tasks", "", "the folder of tasks (default eval/tasks of the repository)")
	extra := fs.String("extra-tasks", "", "a folder of more tasks")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dirs := []string{orDefault(*tasksDir, filepath.Join(repoRoot(), "eval", "tasks"))}
	if *extra != "" {
		dirs = append(dirs, *extra)
	}
	tasks, err := task.LoadAll(dirs...)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tSUITES\tLIMIT\tPURPOSE")
	for _, t := range tasks {
		fmt.Fprintf(w, "%s\t%s\t%ds\t%s\n", t.ID, strings.Join(t.Suites, ","), t.LimitSeconds, t.Purpose)
	}
	return w.Flush()
}
