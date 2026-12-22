package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
)

// summary is the readings of one task's trials.
type summary struct {
	Task             string `json:"task"`
	Trials           int    `json:"trials"`
	Passes           int    `json:"passes"`
	FalseCompletions int    `json:"false_completions"`
	TimedOut         int    `json:"timed_out"`
	// CostUSD is the sum of the trials' costs, what was spent; it is absent
	// when a trial's is.
	CostUSD        *float64 `json:"cost_usd,omitempty"`
	CostPerSuccess *float64 `json:"cost_per_success,omitempty"`
	// Readings are each reading's spread over the trials that report it, by
	// name; a reading no trial reports is absent.
	Readings map[string]metrics.Spread `json:"readings,omitempty"`
	// CompactionErrors are what the failed compactions of the trials said,
	// their cause and text, each with how many failed so; a canceled one is
	// left out, as metrics.FailedCompactions leaves it.
	CompactionErrors map[string]int `json:"compaction_errors,omitempty"`
}

// total is what a whole run spent over what passed. It holds no median, as
// a median across different tasks means nothing.
type total struct {
	Trials         int      `json:"trials"`
	Passes         int      `json:"passes"`
	CostUSD        *float64 `json:"cost_usd,omitempty"`
	CostPerSuccess *float64 `json:"cost_per_success,omitempty"`
}

// runReport is a run's report: a summary per task and the run's total.
type runReport struct {
	Tasks []summary `json:"tasks"`
	Total total     `json:"total"`
}

// column is a fixed reading: its name, its title in the table, how its
// values are written, and how it is read from a trial.
type column struct {
	key, title string
	format     func(float64) string
	of         func(metrics.Result) *float64
}

// columns are the fixed readings, in the order the table and the JSON
// list them.
var columns = []column{
	{"wall_seconds", "WALL S", oneDecimal, func(m metrics.Result) *float64 { return m.WallSeconds }},
	{"requests", "REQUESTS", plain, func(m metrics.Result) *float64 { return number(m.Requests) }},
	{"tool_calls", "CALLS", plain, func(m metrics.Result) *float64 { return number(m.ToolCalls) }},
	{"wasted_calls", "WASTED", plain, func(m metrics.Result) *float64 { return number(m.WastedCalls) }},
	{"rereads", "REREADS", plain, func(m metrics.Result) *float64 { return number(m.Rereads) }},
	{"tool_errors", "ERRORS", plain, func(m metrics.Result) *float64 { return number(m.ToolErrors) }},
	{"recovered_errors", "RECOVERED", plain, func(m metrics.Result) *float64 { return number(m.RecoveredErrors) }},
	{"cost_usd", "COST", cost, func(m metrics.Result) *float64 { return m.CostUSD }},
	{"score", "SCORE", percentOf, func(m metrics.Result) *float64 { return m.Score }},
	{"compactions", "COMPACTIONS", plain, func(m metrics.Result) *float64 { return number(m.Compactions) }},
	{"merges", "MERGES", plain, func(m metrics.Result) *float64 { return number(m.Merges) }},
	{"compaction_failures", "FAILED COMPACTIONS", plain, func(m metrics.Result) *float64 { return number(m.CompactionFailures) }},
	{"compaction_seconds", "COMPACTION S", oneDecimal, func(m metrics.Result) *float64 { return m.CompactionSeconds }},
	{"recap_cost_usd", "RECAP COST", cost, func(m metrics.Result) *float64 { return m.RecapCostUSD }},
	{"cache_hit_rate", "CACHE HIT", percentOf, func(m metrics.Result) *float64 { return m.CacheHitRate }},
	{"steady_cache_hit_rate", "STEADY HIT", percentOf, func(m metrics.Result) *float64 { return m.SteadyCacheHitRate }},
	{"context_growth", "GROWTH/REQ", rounded, func(m metrics.Result) *float64 { return m.ContextGrowth }},
	{"cache_breaks", "CACHE BREAKS", plain, func(m metrics.Result) *float64 { return optionalNumber(m.CacheBreaks) }},
	{"tool_result_share", "TOOL SHARE", percentOf, func(m metrics.Result) *float64 { return m.ToolResultShare }},
	{"peak_context_tokens", "PEAK CTX", rounded, func(m metrics.Result) *float64 { return optionalNumber(m.PeakContextTokens) }},
	{"subagents", "SUBAGENTS", plain, func(m metrics.Result) *float64 { return number(m.Subagents) }},
	{"subagent_turns", "SUB TURNS", plain, func(m metrics.Result) *float64 { return number(m.SubagentTurns) }},
	{"subagent_cost_usd", "SUB COST", cost, func(m metrics.Result) *float64 { return m.SubagentCostUSD }},
	{"spawn_latency_ms", "SPAWN MS", oneDecimal, func(m metrics.Result) *float64 { return m.SpawnLatencyMS }},
	{"bytes_after_spawn", "BYTES AFTER SPAWN", rounded, func(m metrics.Result) *float64 { return optionalNumber(m.BytesAfterSpawn) }},
}

// reading is one named value of a trial.
type reading struct {
	name  string
	value float64
}

// readingsOf is a trial's readings: the fixed ones it reports, in the
// order of columns, then its counts by name.
func readingsOf(m metrics.Result) []reading {
	var out []reading
	for _, c := range columns {
		if v := c.of(m); v != nil {
			out = append(out, reading{c.key, *v})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m.Counts)) {
		out = append(out, reading{name, float64(m.Counts[name])})
	}
	return out
}

// number is n as a reading.
func number(n int) *float64 {
	v := float64(n)
	return &v
}

// optionalNumber is *n as a reading, absent when n is.
func optionalNumber(n *int) *float64 {
	if n == nil {
		return nil
	}
	return number(*n)
}

// readSource reads the trials of a run's folder, from its trials.jsonl, or
// of a file of lines, such as a kept baseline.
func readSource(path string) ([]line, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		path = filepath.Join(path, trialsFile)
	}
	return readLines(path)
}

// parseArgs parses fs over args, with its flags before, between or after
// the operands, and returns the operands.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var operands []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return operands, nil
		}
		operands = append(operands, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// reportCommand is report: it reads a run's trials, from its folder or a
// kept file, and prints its table, or its JSON under --json, and under
// --html writes the curves of its trials to a page.
func reportCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(out)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	page := fs.String("html", "", "also write the curves of the run's trials to this HTML file")
	operands, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(operands) != 1 {
		return errors.New("report: name a run's folder or a kept file")
	}
	lines, err := readSource(operands[0])
	if err != nil {
		return err
	}
	if *page != "" {
		head := pageHead{heading: "Curves of a run", title: filepath.Base(filepath.Clean(operands[0]))}
		if err := writePage(*page, head, runTrials(lines)); err != nil {
			return err
		}
	}
	rep := summarize(lines)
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

// summarize reads the lines per task, in the order tasks first appear, and
// totals them.
func summarize(lines []line) runReport {
	order, byTask := groupByTask(lines)
	rep := runReport{Total: totalOf(lines)}
	for _, id := range order {
		rep.Tasks = append(rep.Tasks, summaryOf(id, byTask[id]))
	}
	return rep
}

// summaryOf reads one task's trials.
func summaryOf(id string, lines []line) summary {
	s := summary{Task: id, Trials: len(lines)}
	results := make([]metrics.Result, len(lines))
	for i, l := range lines {
		results[i] = l.Metrics
		if l.Metrics.Pass {
			s.Passes++
		}
		if l.Metrics.FalseCompletion {
			s.FalseCompletions++
		}
		if l.Trace.Process.TimedOut {
			s.TimedOut++
		}
		s.CompactionErrors = addFailures(s.CompactionErrors, l.Trace.Marks)
	}
	s.CostUSD = totalCost(results)
	s.CostPerSuccess = metrics.CostPerSuccess(results)
	s.Readings = spreadsOf(lines)
	return s
}

// totalOf is the total of a run's trials.
func totalOf(lines []line) total {
	t := total{Trials: len(lines)}
	results := make([]metrics.Result, len(lines))
	for i, l := range lines {
		results[i] = l.Metrics
		if l.Metrics.Pass {
			t.Passes++
		}
	}
	t.CostUSD = totalCost(results)
	t.CostPerSuccess = metrics.CostPerSuccess(results)
	return t
}

// spreadsOf is the spread of each reading over the trials that report it.
func spreadsOf(lines []line) map[string]metrics.Spread {
	values := map[string][]float64{}
	for _, l := range lines {
		for _, r := range readingsOf(l.Metrics) {
			values[r.name] = append(values[r.name], r.value)
		}
		// Derive these counts from the trace so saved runs stay comparable.
		if n := metrics.ToolResultBytes(l.Trace.Requests); n != nil {
			values["tool_result_bytes"] = append(values["tool_result_bytes"], float64(*n))
		}
		if n := metrics.CompactionTokensRemoved(l.Trace.Marks); n != nil {
			values["compaction_tokens_removed"] = append(values["compaction_tokens_removed"], float64(*n))
		}
	}
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]metrics.Spread, len(values))
	for name, vs := range values {
		out[name] = *metrics.SpreadOf(vs)
	}
	return out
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

// readingOrder is the names of the readings of any of sets: the fixed ones
// in the order of columns, then the others, the counts, by name.
func readingOrder(sets ...map[string]metrics.Spread) []string {
	fixed := map[string]bool{}
	var order []string
	for _, c := range columns {
		fixed[c.key] = true
		if anyHas(sets, c.key) {
			order = append(order, c.key)
		}
	}
	others := map[string]bool{}
	for _, set := range sets {
		for name := range set {
			if !fixed[name] {
				others[name] = true
			}
		}
	}
	return append(order, slices.Sorted(maps.Keys(others))...)
}

// anyHas reports whether one of sets holds key.
func anyHas(sets []map[string]metrics.Spread, key string) bool {
	for _, set := range sets {
		if _, ok := set[key]; ok {
			return true
		}
	}
	return false
}

// formatOf is how a reading's values are written: its column's way, or as
// a plain number for a count.
func formatOf(name string) func(float64) string {
	for _, c := range columns {
		if c.key == name {
			return c.format
		}
	}
	return plain
}

// printReport prints the report as a table, one row per task, each task's
// counts under the table, and the run's total.
func printReport(out io.Writer, rep runReport) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	titles := []string{"TASK", "PASS", "FALSE DONE"}
	for _, c := range columns {
		titles = append(titles, c.title)
	}
	fmt.Fprintln(w, strings.Join(titles, "\t"))
	for _, s := range rep.Tasks {
		fmt.Fprintln(w, strings.Join(rowOf(s), "\t"))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	for _, s := range rep.Tasks {
		if counts := countsText(s.Readings); counts != "" {
			fmt.Fprintf(out, "%s: %s\n", s.Task, counts)
		}
		for _, failure := range failureLines(s.CompactionErrors) {
			fmt.Fprintf(out, "%s: compactions failed %s\n", s.Task, failure)
		}
	}
	fmt.Fprintln(out, totalText(rep.Total))
	return nil
}

// rowOf is one task's row of the table.
func rowOf(s summary) []string {
	cells := []string{s.Task, passText(s), strconv.Itoa(s.FalseCompletions)}
	for _, c := range columns {
		cells = append(cells, spreadCell(s.Readings, c.key))
	}
	return cells
}

// passText is a task's passes over its trials, as 2/3.
func passText(s summary) string { return fmt.Sprintf("%d/%d", s.Passes, s.Trials) }

// spreadCell writes the spread of a reading, or notReported when it is
// absent.
func spreadCell(readings map[string]metrics.Spread, name string) string {
	s, ok := readings[name]
	if !ok {
		return notReported
	}
	return spreadText(s, formatOf(name))
}

// spreadText writes a spread as its median, followed by [min–max] when it
// holds more than one value and they differ.
func spreadText(s metrics.Spread, format func(float64) string) string {
	text := format(s.Median)
	if s.N > 1 && s.Min != s.Max {
		text += " [" + format(s.Min) + "–" + format(s.Max) + "]"
	}
	return text
}

// countsText writes a task's counts as name=spread, ordered by name.
func countsText(readings map[string]metrics.Spread) string {
	var parts []string
	for _, name := range readingOrder(readings) {
		if !isColumn(name) {
			parts = append(parts, name+"="+spreadCell(readings, name))
		}
	}
	return strings.Join(parts, " ")
}

// isColumn reports whether name is a fixed reading.
func isColumn(name string) bool {
	return slices.ContainsFunc(columns, func(c column) bool { return c.key == name })
}

// totalText writes the run's total: trials, passes, dollars spent and
// dollars per pass.
func totalText(t total) string {
	return fmt.Sprintf("total: %d trials, %d passes, %s spent, %s per pass",
		t.Trials, t.Passes, decimal(t.CostUSD, "$%.4f"), decimal(t.CostPerSuccess, "$%.4f"))
}

// count formats *n, or notReported when it is absent.
func count(n *int) string {
	if n == nil {
		return notReported
	}
	return fmt.Sprintf("%d", *n)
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

// plain writes a value with as many decimals as it needs, as a count or a
// median of counts.
func plain(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// oneDecimal writes a value to one decimal.
func oneDecimal(v float64) string { return fmt.Sprintf("%.1f", v) }

// rounded writes a value rounded to a whole number.
func rounded(v float64) string { return fmt.Sprintf("%.0f", v) }

// cost writes an amount of US dollars to the hundredth of a cent.
func cost(v float64) string { return fmt.Sprintf("$%.4f", v) }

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
