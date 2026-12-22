package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/metrics"
)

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

// wholePercent is a share of 1, all of a thing, as a percentage.
const wholePercent = 100

// percent formats a share as a percentage, or notReported.
func percent(v *float64) string {
	if v == nil {
		return notReported
	}
	return fmt.Sprintf("%.0f%%", *v*wholePercent)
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
