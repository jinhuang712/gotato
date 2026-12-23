package main

import (
	"errors"
	"strings"
	"testing"
)

// callEval runs gotato-eval with args and returns what it printed.
func callEval(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := dispatch(t.Context(), args, &out)
	return out.String(), err
}

// Every command answers -h with its line, its purpose and its flags, and a
// question answered is no failure.
func TestEveryCommandAnswersHelp(t *testing.T) {
	for _, c := range commands {
		out, err := callEval(t, c.name, "-h")
		if err != nil || !strings.Contains(out, c.name) || !strings.Contains(out, "-") {
			t.Errorf("%s -h printed %q and gave %v", c.name, out, err)
		}
	}
}

// A word a command does not take is refused by each, and a missing one too.
func TestACommandRefusesAStrayWord(t *testing.T) {
	for name, enough := range map[string][]string{
		"run":     {"--suite", "smoke", "--model", "anthropic/claude-haiku-5-5", "--max-cost", "1", "--dry-run"},
		"list":    nil,
		"changed": {"-n"},
		"report":  {"a"},
		"diff":    {"a", "b"},
		"keep":    {"a", "b"},
	} {
		_, err := callEval(t, append(append([]string{name}, enough...), "stray")...)
		if err == nil || !strings.Contains(err.Error(), "takes") {
			t.Errorf("%s took a stray word: %v", name, err)
		}
	}
	if _, err := callEval(t, "diff", "a"); err == nil || !strings.Contains(err.Error(), "<A> <B>") {
		t.Errorf("diff of one run gave %v, want its operands named", err)
	}
}

// A call without a command, or with one there is none of, prints a line for
// each command.
func TestTheUsageNamesEveryCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"nonsense"}} {
		_, err := callEval(t, args...)
		if !errors.Is(err, errUsage) {
			t.Fatalf("%q gave %v", args, err)
		}
		for _, c := range commands {
			if !strings.Contains(err.Error(), "gotato-eval "+c.name) {
				t.Errorf("the usage lacks %s:\n%s", c.name, err)
			}
		}
	}
}
