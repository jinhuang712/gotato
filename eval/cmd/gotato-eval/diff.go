package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// side is one run of a comparison: where it was read from, its trials and
// their report.
type side struct {
	path   string
	lines  []line
	report runReport
}

// The numbers of a comparison.
const (
	// sides is how many runs diff compares.
	sides = 2
	// minMarked is the fewest trials each side must report a reading in for
	// a change of it to be marked.
	minMarked = 2
	// shortCommitLength is how many characters of a commit the head shows.
	shortCommitLength = 12
)

// changedMark ends a row whose spreads on the two sides share no value.
const changedMark = "*"

// diffCommand is diff: it prints two runs, each a run's folder or a kept
// file, task by task, marks each reading whose spreads do not overlap, and
// under --html writes both runs' curves on the same axes. It fails when a
// task that passed a trial in A passes none in B, after printing.
func diffCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(out)
	page := fs.String("html", "", "also write the curves of both runs to this HTML file")
	operands, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(operands) != sides {
		return errors.New("diff: name two runs, A and B, each a run's folder or a kept file")
	}
	a, err := readSide(operands[0])
	if err != nil {
		return err
	}
	b, err := readSide(operands[1])
	if err != nil {
		return err
	}
	if *page != "" {
		if err := writeDiffPage(*page, a, b); err != nil {
			return err
		}
	}
	if err := printDiff(out, a, b); err != nil {
		return err
	}
	return lostPasses(a, b)
}

// readSide reads one run of a comparison.
func readSide(path string) (side, error) {
	lines, err := readSource(path)
	if err != nil {
		return side{}, err
	}
	return side{path: path, lines: lines, report: summarize(lines)}, nil
}

// envField is a part of a trial's setting the head of a comparison names:
// its value in a trial, and how a run's values are put together, which is
// each once in a list when join is nil.
type envField struct {
	name string
	of   func(trace.Env) string
	join func(values []string) string
}

// variantField is the variant a run tries.
var variantField = envField{name: "variant", of: func(e trace.Env) string { return e.Variant }}

// modelField is the model a run plays.
var modelField = envField{name: "model", of: func(e trace.Env) string { return e.Model }}

// parallelField is the most trials a run played at once, which moves the time
// a trial takes and no other reading.
var parallelField = envField{name: "parallel", of: func(e trace.Env) string {
	if e.Parallel == 0 {
		return ""
	}
	return strconv.Itoa(e.Parallel)
}, join: largest}

// envFields are the parts of the setting the head names, in order.
var envFields = []envField{
	variantField,
	{name: "commit", of: func(e trace.Env) string { return shortCommit(e.Commit) }},
	modelField,
	{name: "effort", of: func(e trace.Env) string { return e.Effort }},
	parallelField,
}

// largest is the largest of values, which are numbers.
func largest(values []string) string {
	most := 0
	for _, v := range values {
		if n, err := strconv.Atoi(v); err == nil {
			most = max(most, n)
		}
	}
	return strconv.Itoa(most)
}

// shortCommit is a commit's first characters, keeping dirtySuffix.
func shortCommit(commit string) string {
	base, dirty := strings.CutSuffix(commit, dirtySuffix)
	if len(base) > shortCommitLength {
		base = base[:shortCommitLength]
	}
	if dirty {
		base += dirtySuffix
	}
	return base
}

// envValue is the values of a field over a side's trials, each once in the
// order first seen, or notReported when none has one.
func envValue(lines []line, f envField) string {
	var values []string
	for _, l := range lines {
		if v := f.of(l.Trace.Env); v != "" && !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	switch {
	case len(values) == 0:
		return notReported
	case f.join != nil:
		return f.join(values)
	}
	return strings.Join(values, ",")
}

// printDiff prints the head, then a block per task on both sides, then the
// tasks on one side only.
func printDiff(out io.Writer, a, b side) error {
	printHead(out, a, b)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	bTasks := tasksByID(b.report)
	var onlyA []string
	for _, s := range a.report.Tasks {
		other, ok := bTasks[s.Task]
		if !ok {
			onlyA = append(onlyA, s.Task)
			continue
		}
		printTaskDiff(w, s, other)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	for i, s := range []side{a, b} {
		for _, task := range s.report.Tasks {
			for _, failure := range failureLines(task.CompactionErrors) {
				fmt.Fprintf(out, "%s %s: compactions failed %s\n", sideName(i), task.Task, failure)
			}
		}
	}
	printOneSided(out, "A", onlyA)
	printOneSided(out, "B", missingFrom(b.report, tasksByID(a.report)))
	return nil
}

// printHead prints each side's path and setting, which parts of the
// setting differ, and the tasks too few trials leave unmarked.
func printHead(out io.Writer, a, b side) {
	var differ []string
	for _, f := range envFields {
		if envValue(a.lines, f) != envValue(b.lines, f) {
			differ = append(differ, f.name)
		}
	}
	for i, s := range []side{a, b} {
		parts := []string{sideName(i), s.path}
		for _, f := range envFields {
			parts = append(parts, f.name+"="+envValue(s.lines, f))
		}
		fmt.Fprintln(out, strings.Join(parts, "  "))
	}
	fmt.Fprintf(out, "differ: %s\n", orDefault(strings.Join(differ, ", "), "none"))
	if few := fewTrials(a.report, b.report); len(few) > 0 {
		fmt.Fprintf(out, "fewer than %d trials on a side, so no change is marked: %s\n", minMarked, strings.Join(few, ", "))
	}
	fmt.Fprintln(out)
}

// sideName is "A" for the first side and "B" for the second.
func sideName(i int) string { return string(rune('A' + i)) }

// fewTrials is the tasks on both sides that have fewer than minMarked
// trials on one of them.
func fewTrials(a, b runReport) []string {
	bTasks := tasksByID(b)
	var few []string
	for _, s := range a.Tasks {
		if other, ok := bTasks[s.Task]; ok && min(s.Trials, other.Trials) < minMarked {
			few = append(few, s.Task)
		}
	}
	return few
}

// tasksByID is a report's tasks by their id.
func tasksByID(rep runReport) map[string]summary {
	out := make(map[string]summary, len(rep.Tasks))
	for _, s := range rep.Tasks {
		out[s.Task] = s
	}
	return out
}

// missingFrom is the tasks of rep that others does not hold, in order.
func missingFrom(rep runReport, others map[string]summary) []string {
	var missing []string
	for _, s := range rep.Tasks {
		if _, ok := others[s.Task]; !ok {
			missing = append(missing, s.Task)
		}
	}
	return missing
}

// printOneSided names the tasks on one side only.
func printOneSided(out io.Writer, name string, tasks []string) {
	if len(tasks) > 0 {
		fmt.Fprintf(out, "only in %s: %s\n", name, strings.Join(tasks, ", "))
	}
}

// printTaskDiff prints one task's block: its id, its passes, and a row per
// reading with A's spread and B's, marked when they changed.
func printTaskDiff(w io.Writer, a, b summary) {
	fmt.Fprintln(w, a.Task)
	fmt.Fprintf(w, "  pass\t%s\t%s\n", passText(a), passText(b))
	for _, name := range readingOrder(b.Readings, a.Readings) {
		mark := ""
		if changed(a.Readings, b.Readings, name) {
			mark = "\t" + changedMark
		}
		fmt.Fprintf(w, "  %s\t%s\t%s%s\n", name, spreadCell(a.Readings, name), spreadCell(b.Readings, name), mark)
	}
}

// changed reports whether a reading's spreads on the two sides share no
// value, each side with at least minMarked trials reporting it.
func changed(a, b map[string]metrics.Spread, name string) bool {
	sa, okA := a[name]
	sb, okB := b[name]
	return okA && okB && sa.N >= minMarked && sb.N >= minMarked && sa.Apart(sb)
}

// lostPasses is an error naming the tasks that passed a trial in A and
// pass none in B, or nil when there are none.
func lostPasses(a, b side) error {
	bTasks := tasksByID(b.report)
	var lost []string
	for _, s := range a.report.Tasks {
		if other, ok := bTasks[s.Task]; ok && s.Passes > 0 && other.Passes == 0 {
			lost = append(lost, s.Task)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return fmt.Errorf("passed in A and in no trial of B: %s", strings.Join(lost, ", "))
}

// writeDiffPage writes the curves of both runs to one page, on the same
// axes: A's trials in the first series color, B's in the second, each side
// named by its variant.
func writeDiffPage(path string, a, b side) error {
	labels := sideLabels(a, b)
	var trials []drawnTrial
	for i, s := range []side{a, b} {
		for _, l := range s.lines {
			trials = append(trials, drawnTrial{line: l, side: labels[i], color: colorOf(i)})
		}
	}
	head := pageHead{heading: "Curves of two runs", title: a.path + " vs " + b.path}
	return writePage(path, head, trials)
}

// sideLabels names each side by its variant, or by "A" or "B" when it has
// none; two sides named alike are "A" and "B".
func sideLabels(a, b side) [sides]string {
	var labels [sides]string
	for i, s := range []side{a, b} {
		labels[i] = envValue(s.lines, variantField)
		if labels[i] == notReported {
			labels[i] = sideName(i)
		}
	}
	if labels[0] == labels[1] {
		return [sides]string{sideName(0), sideName(1)}
	}
	return labels
}
