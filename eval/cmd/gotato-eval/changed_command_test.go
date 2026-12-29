package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// answering is a gotato whose model answered one request, and mute is one that
// does not offer the model.
const (
	answering = `package main

import "fmt"

func main() {
	fmt.Println(` + "`" + `{"kind":"run_started","run_id":"r1"}
{"kind":"reply_ended","run_id":"r1","turn":1,"message":{"id":"m1","role":"assistant","usage":{"input_tokens":1000,"output_tokens":10}}}
{"kind":"run_ended","run_id":"r1","status":"completed"}` + "`" + `)
}
`
	mute = `package main

import "log"

func main() { log.Fatal("the model is not offered") }
`
)

// changedRepo is a repository whose harness holds the gotato base in its first
// commit and head in its working tree, with one task and one baseline.
func changedRepo(t *testing.T, base, head string) repo {
	t.Helper()
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "-buildvcs=false")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.test")
	}
	root := repo(t.TempDir())
	write := func(text string, elements ...string) {
		path := root.path(elements...)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("module example.test/harness\n\ngo 1.27\n", harnessDir, "go.mod")
	write(base, headlessCommand, "main.go")
	write("/eval/results/\n", ".gitignore")
	stubTask(t, root.path(tasksDir), "answer")
	kept := trialOf(trialSpec{task: "answer", trial: 1, pass: true, cost: 0.01})
	kept.Trace.Env.Model = "anthropic/claude-haiku-5-5"
	if err := writeKept(root.path(baselinesDir, "first.jsonl"), []trial{kept}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "base"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = string(root)
		if said, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", args, err, said)
		}
	}
	write(head, headlessCommand, "main.go")
	return root
}

// changed builds the fork and the working tree, plays each trial on both, prints
// the two beside each other and leaves a record of each and no checkout. A base
// that gets no answer lets the change stand alone, and a change that gets none
// is a failure.
func TestChangedPlaysTheForkAndTheTree(t *testing.T) {
	cases := []struct {
		name, base, head string
		says, fails      string
		records          int
	}{
		{"both answer", answering, answering + "\n// changed\n", "commit them with the change", "", 2},
		{"the base lacks the model", mute, answering, "head stands alone", "", 1},
		{"the change is mute", answering, mute, "base stands alone", "head: 3 trials got no answer", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := changedRepo(t, c.base, c.head)
			t.Chdir(string(root))
			var out bytes.Buffer
			err := dispatch(t.Context(), []string{"changed", "--base", "main", "--task", "answer", "--max-cost", "1"}, &out)
			if (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
				t.Errorf("changed gave %v, want %q", err, c.fails)
			}
			if !strings.Contains(out.String(), c.says) {
				t.Errorf("changed does not say %q:\n%s", c.says, out.String())
			}
			if records, _ := filepath.Glob(root.path(runsDir, "*.jsonl")); len(records) != c.records {
				t.Errorf("the records are %q, want %d", records, c.records)
			}
			if trees, err := git(t.Context(), root, "worktree", "list"); err != nil || strings.Contains(trees, "\n") {
				t.Errorf("a checkout is left: %s, %v", trees, err)
			}
		})
	}
}

// changed whose trials cost far more than the baseline says plays one pair,
// learns their cost from it, and stops there with the two sides compared.
func TestChangedStopsAfterADearPair(t *testing.T) {
	dear := strings.Replace(answering, `"input_tokens":1000,`, `"input_tokens":1000000,`, 1)
	root := changedRepo(t, dear, dear+"\n// changed\n")
	t.Chdir(string(root))
	rates, err := ratesOf(catalog.Embedded(), "anthropic/claude-haiku-5-5")
	if err != nil {
		t.Fatal(err)
	}
	twoAndAHalf := strconv.FormatFloat(2.5*rates.Cost(models.Usage{InputTokens: 1_000_000, OutputTokens: 10}), 'f', -1, 64)
	out, err := callEval(t, "changed", "--base", "main", "--task", "answer", "--max-cost", twoAndAHalf)
	if !errors.Is(err, errCostCap) {
		t.Errorf("err = %v, want the cost cap", err)
	}
	for _, want := range []string{"4 of 6 trials not started", "commit them with the change"} {
		if !strings.Contains(out, want) {
			t.Errorf("changed does not say %q:\n%s", want, out)
		}
	}
	records, _ := filepath.Glob(root.path(runsDir, "*.jsonl"))
	for _, record := range records {
		if trials, err := readTrials(record); err != nil || len(trials) != 1 {
			t.Errorf("%s holds %d trials, want 1: %v", record, len(trials), err)
		}
	}
	if len(records) != 2 {
		t.Errorf("the records are %q, want one of each side", records)
	}
}

// changed refuses what run and list refuse of a task: a count with the name of
// a reading of every trial.
func TestChangedRefusesACountNamedForAReading(t *testing.T) {
	root := changedRepo(t, answering, answering+"\n// changed\n")
	spec := `{"id":"answer","limit_seconds":1,"prompts":["go"],"counts":[{"name":"requests","tool":"bash"}]}`
	if err := os.WriteFile(root.path(tasksDir, "answer", "task.json"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(string(root))
	if _, err := callEval(t, "changed", "-n", "--base", "main", "--task", "answer"); err == nil || !strings.Contains(err.Error(), "requests") {
		t.Errorf("a count named for a reading gave %v", err)
	}
}
