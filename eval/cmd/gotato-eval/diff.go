package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/metrics"
)

// minMarked is the fewest trials each side must report a reading in for a
// change of it to be marked.
const minMarked = 2

// changedMark ends a row whose spreads on the two sides share no value.
const changedMark = "*"

// bindDiff is diff: it prints two runs, each a run's folder or a kept file,
// task by task, marks each reading whose spreads do not overlap, and under
// --html writes both runs' curves on the same axes. It fails when a task that
// passed a trial in A passes none in B, after printing.
func bindDiff(fs *flag.FlagSet) action {
	page := fs.String("html", "", "also write the curves of both runs to this HTML `file`")
	return func(_ context.Context, operands []string, out io.Writer) error {
		runs, err := readRuns(operands)
		if err != nil {
			return err
		}
		a, b := runs[0], runs[1]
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
}

// printDiff prints the head, then a block per task on both sides, then the
// tasks on one side only.
func printDiff(out io.Writer, a, b *run) error {
	repA, repB := summarize(a.trials), summarize(b.trials)
	printHead(out, a, b)
	if few := fewTrials(repA, repB); len(few) > 0 {
		fmt.Fprintf(out, "fewer than %d trials on a side, so no change is marked: %s\n", minMarked, strings.Join(few, ", "))
	}
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	bTasks := tasksByID(repB)
	for _, s := range repA.Tasks {
		if other, ok := bTasks[s.Task]; ok {
			printTaskDiff(w, s, other)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	printFailedCompactions(out, sideName(0), repA)
	printFailedCompactions(out, sideName(1), repB)
	printOneSided(out, sideName(0), missingFrom(repA, bTasks))
	printOneSided(out, sideName(1), missingFrom(repB, tasksByID(repA)))
	return nil
}

// printHead prints each side's path and setting, and which parts of the
// setting differ.
func printHead(out io.Writer, a, b *run) {
	var differ []string
	for _, f := range settingFields {
		if f.of(a) != f.of(b) {
			differ = append(differ, f.name)
		}
	}
	for i, r := range []*run{a, b} {
		parts := []string{sideName(i), r.path}
		for _, f := range settingFields {
			parts = append(parts, f.name+"="+cmp.Or(f.of(r), notReported))
		}
		fmt.Fprintln(out, strings.Join(parts, "  "))
	}
	fmt.Fprintf(out, "differ: %s\n", cmp.Or(strings.Join(differ, ", "), "none"))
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

// printFailedCompactions says for each task of a side why its compactions
// failed.
func printFailedCompactions(out io.Writer, side string, rep runReport) {
	for _, s := range rep.Tasks {
		for _, failure := range failureLines(s.CompactionErrors) {
			fmt.Fprintf(out, "%s %s: compactions failed %s\n", side, s.Task, failure)
		}
	}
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
		if movedApart(a.Readings, b.Readings, name) {
			mark = "\t" + changedMark
		}
		fmt.Fprintf(w, "  %s\t%s\t%s%s\n", name, spreadCell(a.Readings, name), spreadCell(b.Readings, name), mark)
	}
}

// movedApart reports whether a reading's spreads on the two sides share no
// value, each side with at least minMarked trials reporting it.
func movedApart(a, b map[string]metrics.Spread, name string) bool {
	sa, okA := a[name]
	sb, okB := b[name]
	return okA && okB && sa.N >= minMarked && sb.N >= minMarked && sa.Apart(sb)
}

// lostPasses is an error naming the tasks that passed a trial in A and
// pass none in B, or nil when there are none.
func lostPasses(a, b *run) error {
	bTasks := tasksByID(summarize(b.trials))
	var lost []string
	for _, s := range summarize(a.trials).Tasks {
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
func writeDiffPage(path string, a, b *run) error {
	labelA, labelB := sideLabels(variantOf(a), variantOf(b))
	trials := append(drawnAs(a, labelA, 0), drawnAs(b, labelB, 1)...)
	head := pageHead{heading: "Curves of two runs", title: a.path + " vs " + b.path}
	return writePage(path, head, trials)
}

// drawnAs is the trials of r, all named side and drawn in the i-th color.
func drawnAs(r *run, side string, i int) []drawnTrial {
	out := make([]drawnTrial, len(r.trials))
	for j, t := range r.trials {
		out[j] = drawnTrial{trial: t, side: side, color: colorOf(i)}
	}
	return out
}

// sideLabels names two sides by their variants, or by "A" or "B" one that has
// none; two sides named alike are "A" and "B".
func sideLabels(variantA, variantB string) (a, b string) {
	a, b = cmp.Or(variantA, sideName(0)), cmp.Or(variantB, sideName(1))
	if a == b {
		return sideName(0), sideName(1)
	}
	return a, b
}
