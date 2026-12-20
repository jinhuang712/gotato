package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// flagsBinary writes a shell script that stands in for a gotato-run that takes
// flags: with no arguments it logs what the probe gave it to PROBE_LOG and
// refuses as a wrong use, and with arguments it prints the Events of the
// fixture and says its arguments, then the old variables, on standard error.
func flagsBinary(t *testing.T) string {
	t.Helper()
	return fakeBinary(t, `if [ $# -eq 0 ]; then
	echo "[$GOTATO_PROMPTS][$GOTATO_SIGN_IN]$(cat | wc -c | tr -d ' ')" >> "$PROBE_LOG"
	exit 2
fi
cat "$EVENTS_FIXTURE"
echo "$*" >&2
echo "model=[$GOTATO_MODEL] prompts=[$GOTATO_PROMPTS]" >&2`)
}

// runBinary stands in for the current CLI, which prints its top-level help
// without arguments and accepts trial flags after run.
func runBinary(t *testing.T) string {
	t.Helper()
	return fakeBinary(t, `if [ $# -eq 0 ]; then
	echo "[$GOTATO_PROMPTS][$GOTATO_SIGN_IN]$(cat | wc -c | tr -d ' ')" >> "$PROBE_LOG"
	echo "usage: gotato <command>"
	echo "       gotato run [flags] [prompt words...]"
	exit 0
fi
[ "$1" = run ] || exit 2
cat "$EVENTS_FIXTURE"
echo "$*" >&2
echo "model=[$GOTATO_MODEL] prompts=[$GOTATO_PROMPTS]" >&2`)
}

func TestGotatoRunsTheRunSubcommand(t *testing.T) {
	testGotatoFlagInvocation(t, runBinary(t), "run ")
}

// A gotato-run that takes flags is run with --temporary --json, the model and
// the effort as flags, and the prompts file as --prompts, and with none of the
// old variables set.
func TestGotatoRunsACommandThatTakesFlagsWithFlags(t *testing.T) {
	testGotatoFlagInvocation(t, flagsBinary(t), "")
}

func testGotatoFlagInvocation(t *testing.T, binary, prefix string) {
	t.Helper()
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	t.Setenv("PROBE_LOG", filepath.Join(t.TempDir(), "probe.log"))
	t.Setenv(modelVariable, "")
	t.Setenv(promptsVariable, "")
	out := t.TempDir()
	job := Job{Prompts: []string{"do it"}, Dir: t.TempDir(), OutDir: out, Model: "p/m", Effort: "low", Limit: time.Minute}

	res, err := (&Gotato{Binary: binary}).Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.ReadFile(filepath.Join(out, stderrFile))
	if err != nil {
		t.Fatal(err)
	}
	want := prefix + "--temporary --json --model p/m --effort low --prompts " + filepath.Join(out, promptsFile) + "\nmodel=[] prompts=[]"
	if got := strings.TrimSpace(string(stderr)); got != want {
		t.Errorf("the command saw %q, want %q", got, want)
	}
	if len(res.Trace.Calls) != 4 || res.Trace.Env.Model != "p/m" || res.Trace.Env.Effort != "low" {
		t.Errorf("trace: %d calls, env %+v", len(res.Trace.Calls), res.Trace.Env)
	}
	prompts, err := os.ReadFile(filepath.Join(out, promptsFile))
	if err != nil || string(prompts) != `["do it"]` {
		t.Errorf("the prompts file holds %q (%v)", prompts, err)
	}
}

// An empty model or effort leaves its flag out, so the person's default is kept.
func TestGotatoLeavesOutAnEmptyModelAndEffort(t *testing.T) {
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	t.Setenv("PROBE_LOG", filepath.Join(t.TempDir(), "probe.log"))
	out := t.TempDir()
	job := Job{Prompts: []string{"x"}, Dir: t.TempDir(), OutDir: out, Limit: time.Minute}
	if _, err := (&Gotato{Binary: runBinary(t)}).Run(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	stderr, err := os.ReadFile(filepath.Join(out, stderrFile))
	if err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(string(stderr), "\n"); first != "run --temporary --json --prompts "+filepath.Join(out, promptsFile) {
		t.Errorf("the command's arguments were %q", first)
	}
}

// The probe runs the binary once for all the Runs of a Gotato, even
// concurrent ones, with empty standard input and without GOTATO_PROMPTS and
// GOTATO_SIGN_IN, which would make the command do something.
func TestGotatoProbesOnceWithNothingToDo(t *testing.T) {
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	log := filepath.Join(t.TempDir(), "probe.log")
	t.Setenv("PROBE_LOG", log)
	t.Setenv(promptsVariable, "/should/not/reach/the/probe")
	t.Setenv(signInVariable, "chatgpt")
	g := &Gotato{Binary: runBinary(t)}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			_, err := g.Run(context.Background(), Job{Prompts: []string{"x"}, Dir: t.TempDir(), OutDir: t.TempDir(), Limit: time.Minute})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(raw)); got != "[][]0" {
		t.Errorf("the probe ran as %q (one line of [prompts][sign-in]stdin bytes), want exactly one run with all three empty", got)
	}
}

// oldBinary writes a shell script that stands in for a gotato-run built before
// the command took flags: with no prompt it says so and exits 1, and it takes
// its prompts from GOTATO_PROMPTS.
func oldBinary(t *testing.T) string {
	t.Helper()
	return fakeBinary(t, `if [ -z "$GOTATO_PROMPTS" ]; then
	echo "gotato-run: no prompt given" >&2
	exit 1
fi
cat "$EVENTS_FIXTURE"
echo "$#|$(cat "$GOTATO_PROMPTS")|$GOTATO_MODEL|$GOTATO_EFFORT" >&2`)
}

// A gotato-run that exits 1 for no prompt, as an older one does, is run the
// old way: no arguments, and the three variables.
func TestGotatoRunsACommandThatExits1WithVariables(t *testing.T) {
	t.Setenv("EVENTS_FIXTURE", fixturePath(t, eventsFixture))
	t.Setenv(promptsVariable, "")
	out := t.TempDir()
	job := Job{Prompts: []string{"do it", "then this"}, Dir: t.TempDir(), OutDir: out, Model: "p/m", Effort: "low", Limit: time.Minute}

	res, err := (&Gotato{Binary: oldBinary(t)}).Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.ReadFile(filepath.Join(out, stderrFile))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(stderr)); got != `0|["do it","then this"]|p/m|low` {
		t.Errorf("the command saw %q", got)
	}
	if len(res.Trace.Calls) != 4 {
		t.Errorf("trace: %d calls, want 4", len(res.Trace.Calls))
	}
}
