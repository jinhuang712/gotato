package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
)

func TestDirectInvocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, tc := range []struct {
		args           []string
		input, session string
		code           int
	}{
		{[]string{"--dry-run", "--resume", "abc", "next"}, "", "abc", 0},
		{[]string{"-r", "abc", "--dry-run"}, "next", "abc", 0},
		{[]string{"--dry-run", "--", "session", "--help"}, "", "", 0},
		{[]string{"--dry-run", "--resume", ""}, "next", "", 2},
		{[]string{"run", "--dry-run", "prompt"}, "", "", 2},
		{[]string{"--dry-run", "--session", "abc", "next"}, "", "", 2},
		{[]string{"--dry-run", "-s", "abc", "next"}, "", "", 2},
		{[]string{"--temporary", "hello", "--dry-run"}, "", "", 2},
	} {
		var out, err bytes.Buffer
		code := (Command{}).Execute(tc.args, strings.NewReader(tc.input), &out, &err)
		if code != tc.code || (code != 0 && out.Len() != 0) {
			t.Errorf("%q: exit %d stdout %s stderr %s", tc.args, code, out.String(), err.String())
			continue
		}
		if code == 0 {
			var plan struct {
				Dry     bool   `json:"dry_run"`
				Session string `json:"session_id"`
			}
			if json.Unmarshal(out.Bytes(), &plan) != nil || !plan.Dry || plan.Session != tc.session {
				t.Errorf("unexpected preview %s", out.String())
			}
		}
	}
	if entries, _ := os.ReadDir(home); len(entries) > 0 {
		t.Errorf("unexpected side effects: %v", entries)
	}
}

func TestDirectPromptAndJSONFromStdin(t *testing.T) {
	req := new(requests)
	fakeProvider(t, req.ServeHTTP)
	for _, tc := range []struct {
		args        []string
		input, word string
	}{
		{[]string{"--temporary", "a question"}, "", "a question"},
		{[]string{"--json", "--temporary"}, "stdin question", "stdin question"},
		{[]string{"--temporary", "--", "config", "--help"}, "", "config --help"},
	} {
		var out, notes bytes.Buffer
		if c := (Command{}).Execute(tc.args, strings.NewReader(tc.input), &out, &notes); c != 0 {
			t.Fatalf("%s exit %d: %s", tc.args, c, notes.String())
		}
		bodies := req.seen()
		if len(bodies) == 0 || !strings.Contains(bodies[len(bodies)-1], tc.word) {
			t.Fatalf("missing %q", tc.word)
		}
		if slices.Contains(tc.args, "--json") && !strings.Contains(out.String(), `"kind":"run_ended"`) {
			t.Fatal("not an event stream")
		}
	}
}

func TestDesktopWorkspaceByAlias(t *testing.T) {
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skip(err)
	}
	path, err := folder.Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	rows := []contract.SessionInfo{{ID: "original", Workspace: alias}, {ID: "other", Workspace: t.TempDir()}}
	if got := sessionList(rows, path, 0).Sessions; len(got) != 1 || got[0].ID != "original" {
		t.Fatalf("directory filter: %+v", got)
	}
}

func TestNeverSubmitAmbiguousText(t *testing.T) {
	for _, args := range [][]string{
		{"change", "-r", "id"}, {"review", "-C", "elsewhere"}, {"--title", "--", "hello", "--dry-run"},
		{"hello", "--", "--resume", "id"},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Errorf("accepted misplaced flag: %v", args)
		}
	}
	for _, args := range [][]string{{"stop", "--kind", "interrupt"}, {"stop", "--help"}} {
		if _, err := operate(t, nil, strings.NewReader(""), append([]string{"session", "message", "id"}, args...)...); err == nil {
			t.Errorf("misplaced message flag: %v", args)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--", "-"}, "-"},
		{[]string{"--", "change", "-r", "ID"}, "change -r ID"},
	} {
		got, err := parseOptions(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		text, err := promptsOf(&got, strings.NewReader("private stdin"))
		if err != nil || len(text) != 1 || text[0] != tc.want {
			t.Errorf("%q: got %q (%v)", tc.args, text, err)
		}
	}
	if _, err := promptsOf(&options{words: []string{""}}, strings.NewReader("private stdin")); err == nil {
		t.Error("explicit empty text consumed stdin")
	}
}

func TestInvalidRequestsRemainOffline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cmd := Command{OpenDesktop: func(string) error { t.Fatal("opened Desktop"); return nil }}
	for _, args := range [][]string{{"version", "extra"}, {"session", "open", "--bad"}, {"session", "open", ""}} {
		var out, notes bytes.Buffer
		code := cmd.Execute(args, nil, &out, &notes)
		if code != 2 || out.Len() > 0 {
			t.Errorf("%v exited %d (%s)", args, code, notes.String())
		}
	}
	if files, _ := os.ReadDir(home); len(files) > 0 {
		t.Error("connected to daemon")
	}
}
