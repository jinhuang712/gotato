package cli

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func TestHelpWidthsAndForms(t *testing.T) {
	withDesktop := Command{
		OpenDesktop: func(string) error { return nil },
		Preferences: func(string, []string) (any, error) { return nil, nil },
	}
	for _, cmd := range []Command{{}, withDesktop} {
		bundled := cmd.OpenDesktop != nil
		exec := func(args ...string) string {
			t.Helper()
			var out, notes bytes.Buffer
			if code := cmd.Execute(args, failingReader{}, &out, &notes); code != 0 || notes.Len() > 0 {
				t.Fatalf("%q: %d %s", args, code, notes.String())
			}
			return out.String()
		}
		groups := []operation{
			{}, {Path: "session"}, {Path: "rules"}, {Path: "rules proposals"}, {Path: "config"}, {Path: "config models"},
			{Path: "config providers"}, {Path: "config mcp"}, {Path: "task"}, {Path: "workspace"},
		}
		for _, limit := range []int{60, 80, 100} {
			t.Setenv("COLUMNS", strconv.Itoa(limit))
			root := exec("--help")
			if strings.Contains(root, "gotato run ") || !strings.Contains(root, "--resume") || strings.Contains(root, "--desktop") != bundled || limit == 80 && strings.Count(root, "\n") > 23 {
				t.Fatalf("root help:\n%s", root)
			}
			for _, topic := range append(groups, cmd.operations()...) {
				args := strings.Fields(topic.Path)
				text := exec(append(args, "--help")...)
				if other := exec(append([]string{"help"}, args...)...); other != text {
					t.Fatalf("help forms differ for %q", topic.Path)
				}
				for line := range strings.SplitSeq(text, "\n") {
					if len(line) > limit {
						t.Fatalf("%q over %d columns: %s", topic.Path, limit, line)
					}
				}
			}
		}
	}
}
