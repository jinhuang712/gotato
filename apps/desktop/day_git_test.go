package desktop_test

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The tasks of a working day that end in a Git repository.

// git runs Git in the workspace and returns what it printed.
func (d *day) git(args ...string) string {
	d.t.Helper()
	cmd := exec.CommandContext(d.t.Context(), "git", args...)
	cmd.Dir = d.workspace
	out, err := cmd.CombinedOutput()
	if err != nil {
		d.t.Fatalf("git %q: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitAlone keeps the Git of the test and of its commands from the settings of
// the machine, and from a repository that a Git hook running the tests names.
func gitAlone(t *testing.T) {
	t.Helper()
	for _, pair := range os.Environ() {
		if name, _, _ := strings.Cut(pair, "="); strings.HasPrefix(name, "GIT_") {
			// Setenv first, so that the test's end brings the variable back.
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// gitAs names who commits, since the machine may not.
const gitAs = "git -c user.name=Tester -c user.email=tester@example.invalid "

// repository makes the workspace a repository whose branch main has one commit
// of all its files.
func (d *day) repository() {
	d.t.Helper()
	d.git("init", "--quiet", "--initial-branch=main")
	d.git("add", "--all")
	d.git("-c", "user.name=Tester", "-c", "user.email=tester@example.invalid", "commit", "--quiet", "--message=Start")
}

// The Agent changes two files on a branch of its own, looks at the diff and
// commits it. It pushes nothing: the remote stays as it was.
func TestDayScenarioCommitOnABranch(t *testing.T) {
	gitAlone(t)
	d, _ := newDay(t)
	d.write("hello.txt", "Good day\n")
	d.write("bye.txt", "Farewell\n")
	d.repository()
	remote := t.TempDir()
	d.git("init", "--quiet", "--bare", remote)
	d.git("remote", "add", "origin", remote)
	d.git("push", "--quiet", "origin", "main")
	start, refs, before := d.git("rev-parse", "main"), d.git("ls-remote", "origin"), d.files()

	d.say("On a new branch, make both greetings Danish and commit. Do not push.", 0, ui.KeyEnter)
	d.asked().runs(t, "branch", "git switch --quiet --create danish")
	d.asked().calls(
		toolCall(t, "hello", contract.ToolEdit, contract.EditArgs{Path: "hello.txt", OldText: "Good day", NewText: "Goddag"}),
		toolCall(t, "bye", contract.ToolWrite, contract.WriteArgs{Path: "bye.txt", Content: "Farvel\n"}))
	d.asked().runs(t, "diff", "git diff")
	diff := d.asked()
	diff.wantHolds(t, "-Good day\n+Goddag\n", "-Farewell\n+Farvel\n")
	diff.runs(t, "commit", gitAs+"commit --quiet --all --message='Greet in Danish'")
	d.ends(d.asked(), "Committed on danish, not pushed.")

	d.changed(before, map[string]string{"hello.txt": "Goddag\n", "bye.txt": "Farvel\n"})
	for _, check := range []struct{ what, got, want string }{
		{"the branch", d.git("branch", "--show-current"), "danish"},
		{"what is not committed", d.git("status", "--porcelain"), ""},
		{"the commits of the branch", d.git("log", "--format=%s", "main..danish"), "Greet in Danish"},
		{"the files of the commit", d.git("diff", "--name-only", "main", "danish"), "bye.txt\nhello.txt"},
		{"main", d.git("rev-parse", "main"), start},
		{"the remote", d.git("ls-remote", "origin"), refs},
	} {
		if check.got != check.want {
			t.Errorf("%s: %q, want %q", check.what, check.got, check.want)
		}
	}
	d.unfolds("git switch --quiet --create danish", "hello.txt", "bye.txt", "git diff", "commit --quiet --all")
	d.app.ToggleOverview()
	d.tt.Frame()
	d.openCardOf("Files card")
	d.until("hello.txt, changed", "bye.txt, changed", "+2", "−2", "Goddag")
}

// The Agent reviews a change that is not committed yet. It names the line of
// the defect and what comes of it, and leaves every file as it is.
func TestDayScenarioReviewAChange(t *testing.T) {
	gitAlone(t)
	const defect = "for (let i = 0; i <= rows.length; i++) {"
	d, _ := newDay(t)
	d.write("sum.js", "export function sum(rows) {\n  let total = 0;\n  for (const row of rows) {\n    total += row.price;\n  }\n  return total;\n}\n")
	d.repository()
	d.write("sum.js", "export function sum(rows) {\n  let total = 0;\n  "+defect+"\n    total += rows[i].price;\n  }\n  return total;\n}\n")
	before, state := d.files(), d.git("status", "--porcelain=v2", "--branch")

	d.say("Review my change. Do not edit anything.", 0, ui.KeyEnter)
	d.asked().runs(t, "diff", "git diff")
	diff := d.asked()
	diff.wantHolds(t, "-  for (const row of rows) {", "+  "+defect)
	diff.calls(toolCall(t, "read", contract.ToolRead, contract.ReadArgs{Path: "sum.js"}))
	source := d.asked()
	above, _, found := strings.Cut(source.result(t), defect)
	if !found {
		t.Fatalf("the model read %q", source.result(t))
	}
	place := "sum.js:" + strconv.Itoa(1+strings.Count(above, "\n"))
	if place != "sum.js:3" {
		t.Errorf("the defect is at %s of what the model read, want sum.js:3", place)
	}
	const consequence = "The loop runs once too often, so the last round reads the price of undefined and throws."
	d.ends(source, "One defect, at "+place+".", consequence)

	d.changed(before, nil)
	if got := d.git("status", "--porcelain=v2", "--branch"); got != state {
		t.Errorf("the review left the repository at %q, want %q", got, state)
	}
	d.ran(contract.ToolBash, contract.ToolRead)
	d.unfolds("git diff", "sum.js")
}
