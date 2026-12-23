package cli

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// What the manual says cannot be given together is refused, and each of it is
// taken without the others.
func TestTheManualTellsWhichFlagsExclude(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	forked := "--resume id --fork "
	written := map[string]string{
		"--resume": "--resume id", "--continue": "--continue", "--before": forked + "--before m", "--at": forked + "--at 3",
		"--unbound": "--unbound", "--cd": "--cd .", "--temporary": "--temporary", "--desktop": "--desktop",
		"PROMPT": "hello", "--prompt-file": "--prompt-file p", "--prompts": "--prompts p", "--json": "--json", "--format=json": "--format=json",
	}
	cmd := Command{OpenDesktop: func(string) error { return nil }}
	groups, ok := cmd.manual("").Rules["exclusive"].([][]string)
	if !ok || len(groups) == 0 {
		t.Fatal("the manual tells of no flags that exclude each other")
	}
	for _, group := range groups {
		for i, name := range group {
			alone := strings.Fields(written[name])
			if _, err := parseOptions(alone); err != nil {
				t.Errorf("%s alone: %v", name, err)
			}
			for _, other := range group[i+1:] {
				both := slices.Concat(strings.Fields(written[other]), alone)
				if name != "PROMPT" {
					both = slices.Concat(alone, strings.Fields(written[other]))
				}
				if _, err := parseOptions(both); !errors.Is(err, ErrUsage) {
					t.Errorf("%s with %s: %v", name, other, err)
				}
			}
		}
	}
}
