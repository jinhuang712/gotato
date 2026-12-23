package reftasks

import (
	"fmt"
	"strings"
)

// answersHold is the Check of a task: it wants one answer for each want, and
// each answer to hold its want, as holds says it. An empty want takes any
// answer.
func answersHold(holds func(answer, want string) bool, wants ...string) func([]string) error {
	return func(answers []string) error {
		if len(answers) != len(wants) {
			return fmt.Errorf("got %d answers, want %d", len(answers), len(wants))
		}
		for i, want := range wants {
			if !holds(answers[i], want) {
				return fmt.Errorf("answer %d = %q, want it to hold %q", i+1, answers[i], want)
			}
		}
		return nil
	}
}

// phrase reports whether the answer holds want, in any case.
func phrase(answer, want string) bool {
	return strings.Contains(strings.ToLower(answer), strings.ToLower(want))
}

// words reports whether the answer holds every word of want, each whole and
// in any case. A decimal comma counts as a point.
func words(answer, want string) bool {
	answer = strings.ToLower(strings.ReplaceAll(answer, ",", "."))
	for word := range strings.FieldsSeq(strings.ToLower(want)) {
		if !containsWord(answer, word) {
			return false
		}
	}
	return true
}
