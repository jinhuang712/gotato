package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// shownFailures is how many texts of failed compactions a task shows, the
// most common, and failureChars how much of each.
const (
	shownFailures = 3
	failureChars  = 200
)

// addFailures counts into errs the failed compactions of marks, by cause and
// text, but for those canceled.
func addFailures(errs map[string]int, marks []trace.Mark) map[string]int {
	for _, m := range marks {
		if metrics.FailedCompactions([]trace.Mark{m}) == 0 {
			continue
		}
		if errs == nil {
			errs = map[string]int{}
		}
		text := m.Cause
		if m.Error != "" {
			text += ": " + m.Error
		}
		errs[text]++
	}
	return errs
}

// failureLines are the most common texts of errs, each as "N× text", cut to
// failureChars.
func failureLines(errs map[string]int) []string {
	texts := slices.Collect(maps.Keys(errs))
	slices.SortFunc(texts, func(a, b string) int { return cmp.Or(errs[b]-errs[a], strings.Compare(a, b)) })
	var lines []string
	for _, text := range texts[:min(len(texts), shownFailures)] {
		count := errs[text]
		if runes := []rune(text); len(runes) > failureChars {
			text = string(runes[:failureChars]) + "…"
		}
		lines = append(lines, fmt.Sprintf("%d× %s", count, text))
	}
	return lines
}
