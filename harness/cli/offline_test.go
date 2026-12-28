package cli

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

// A command with a wrong argument says so and starts no Daemon, which would
// leave its files in the home directory.
func TestAWrongUseStartsNoDaemon(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cmd := Command{
		Preferences: func(string, []string) (any, error) { t.Error("read the preferences"); return nil, nil },
		OpenDesktop: func(string) error { t.Error("opened Desktop"); return nil },
	}
	refused := func(args ...string) {
		t.Helper()
		var out, notes bytes.Buffer
		if code := cmd.Execute(args, strings.NewReader(""), &out, &notes); code != exitUsage || out.Len() > 0 {
			t.Errorf("%q exited %d: %s%s", args, code, &out, &notes)
		}
	}
	for _, op := range cmd.operations() {
		path := strings.Fields(op.path)
		if slices.ContainsFunc(op.args, func(a argument) bool { return a.Count == countOne || a.Count == countSome }) {
			refused(path...)
		} else {
			refused(append(path, "--no-such-flag")...)
		}
	}
	for _, args := range []string{
		"session show id more", "session events x --limit nope", "session events x --limit 0", "session list --limit -1",
		"session message x --kind no text", "session workspace x", "session workspace x --cd /no/such --detach",
		"rules list --bad", "rules show x --scope moon", "rules set x --body b --revision=", "rules proposals list --status no",
		"config models soft-ceiling m many", "config models soft-ceiling m", "config models soft-ceiling --suggest m 1",
		"config mcp tool maybe s t", "config providers key drop p", "config experimental set remember maybe",
		"config experimental set", "config scenarios set x --bogus", "task stop one two", "status --bad",
		"schedule list extra", "schedule cancel one two", "schedule cancel --all", "schedule stop one", "schedule a call",
	} {
		refused(strings.Fields(args)...)
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) > 0 {
		t.Errorf("a wrong use wrote %v in the home directory (%v)", entries, err)
	}
}

// The index shows every group, so a command that has a manual is found.
func TestTheIndexShowsEveryGroup(t *testing.T) {
	m := (Command{}).manual("")
	var h helpText
	h.width = 100
	m.index(&h)
	rows := strings.Split(h.String(), "\n")
	shown := func(path []string) bool {
		last := len(path) - 1
		return slices.ContainsFunc(rows, func(row string) bool {
			above, inRow := strings.CutPrefix(row, strings.Join(path[:last], " ")+" ")
			return strings.HasPrefix(row, strings.Join(path, " ")+" ") || inRow && slices.Contains(strings.Fields(above), path[last])
		})
	}
	for _, op := range (Command{}).operations() {
		path := strings.Fields(op.path)
		for n := 1; n < len(path); n++ {
			if !shown(path[:n]) {
				t.Errorf("the index shows no %s", strings.Join(path[:n], " "))
			}
		}
	}
}

// Every query tells who asks it for JSON that JSON is what it prints.
func TestEveryQueryAdvisesOnItsOutput(t *testing.T) {
	t.Setenv("HOME", "")
	for _, args := range []string{
		"session history secret --json", "config experimental --json", "config scenarios list --json", "rules list --json",
		"rules show secret --yaml", "rules proposals list --markdown", "config models list --json", "schedule list --json",
	} {
		var out, notes bytes.Buffer
		code := (Command{}).Execute(strings.Fields(args), strings.NewReader(""), &out, &notes)
		if code != exitUsage || !strings.Contains(notes.String(), "already returns JSON") || strings.Contains(notes.String(), "secret") {
			t.Errorf("%q exited %d: %s", args, code, &notes)
		}
	}
}
