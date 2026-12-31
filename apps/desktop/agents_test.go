package desktop_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// spawns is a call that starts a sub-agent named name.
func spawns(t *testing.T, id, name, mode string) models.ToolCall {
	t.Helper()
	return toolCall(t, id, contract.ToolSpawn, contract.SpawnArgs{Title: name, Prompt: "Task: " + name, Mode: mode})
}

// askedOf is the next requests of the sub-agents named names, in that order,
// whichever comes first.
func (d *day) askedOf(names ...string) []modelCall {
	d.t.Helper()
	calls := make([]modelCall, len(names))
	for range names {
		call := d.asked()
		at := slices.IndexFunc(names, func(name string) bool { return call.holds("Task: " + name) })
		if at < 0 {
			d.t.Fatalf("a request of none of %q", names)
		}
		calls[at] = call
	}
	return calls
}

// card is what the card of the sub-agent named name says after its name.
func (d *day) card(name string) string {
	for _, info := range d.tt.AccessAll() {
		if said, ok := strings.CutPrefix(sentence(info.Name), name+", "); ok {
			return said
		}
	}
	return ""
}

// says waits until the card of the sub-agent named name says want.
func (d *day) says(name, want string) {
	d.t.Helper()
	d.wait(func() string {
		if got := d.card(name); !strings.HasPrefix(got, want) {
			return "said " + want + " on the card of " + name + ", which says " + got
		}
		return ""
	})
}

// workGoes is what the header of work that goes says after "Working".
var workGoes = regexp.MustCompile(`^for \d`)

// works reports how many headers of work the conversation shows that go, and how
// many that are over.
func (d *day) works() (going, over int) {
	for _, text := range d.tt.Texts() {
		switch text = sentence(text); {
		case workGoes.MatchString(text):
			going++
		case strings.HasPrefix(text, "Worked"):
			over++
		}
	}
	return going, over
}

// worked waits until the conversation shows one work, which is over: a Run ends a
// moment after its answer.
func (d *day) worked() {
	d.t.Helper()
	d.wait(func() string {
		if going, over := d.works(); going != 0 || over != 1 {
			return fmt.Sprintf("showed one work that is over: %d go and %d are over", going, over)
		}
		return ""
	})
}

// Two sub-agents work side by side, a card each, while the Agent waits for them.
// Each card says what its sub-agent does and how it ended, and stays once the work is
// over.
func TestTheCardsOfSubAgentsThatAreWaitedFor(t *testing.T) {
	const tests, notes = "Run the tests", "Read the changelog"
	d, again := newDay(t)
	d.say("Check the release", 0, ui.KeyEnter)
	d.asked().reply <- testkit.ToolCalls(spawns(t, "c1", tests, contract.SpawnModeWait), spawns(t, "c2", notes, contract.SpawnModeWait))
	calls := d.askedOf(tests, notes)
	d.says(tests, "Working")
	d.says(notes, "Working")

	calls[0].reply <- testkit.ToolCalls(toolCall(t, "a1", contract.ToolBash, contract.BashArgs{
		ToolCallRecap: "Run every package", Command: "until [ -e go ]; do sleep 0.02; done; echo passed",
	}))
	d.says(tests, "Working Run every package")
	calls[1].reply <- testkit.Text("The changelog names every change.")
	d.says(notes, "Done The changelog names every change.")
	d.says(tests, "Working")

	d.write("go", "")
	d.asked().reply <- testkit.Text("All 214 tests pass.")
	d.says(tests, "Done All 214 tests pass.")
	d.asked().reply <- testkit.Text("The release is ready.")
	d.until("The release is ready.")

	stay := func() {
		d.until("The release is ready.")
		d.says(tests, "Done All 214 tests pass.")
		d.says(notes, "Done The changelog names every change.")
		d.worked()
	}
	stay()
	// A window opened later finds the same cards, whose Events it never followed.
	d.view = again()
	d.until("Check the release")
	if err := d.tt.Click("Check the release"); err != nil {
		t.Fatal(err)
	}
	stay()
}

// A sub-agent in the background goes on after the Agent said that it did. The
// question stays one work until the answer that uses the report.
func TestTheWorkGoesOnWhileASubAgentIsInTheBackground(t *testing.T) {
	const tests = "Run the tests"
	d, _ := newDay(t)
	d.say("Check the release", 0, ui.KeyEnter)
	d.asked().reply <- testkit.ToolCalls(spawns(t, "c1", tests, contract.SpawnModeNotify))
	// The Agent and its sub-agent ask at the same time.
	var child modelCall
	for range 2 {
		if call := d.asked(); call.holds("Task: "+tests) && !call.holds("Check the release") {
			child = call
		} else {
			call.reply <- testkit.Text("The tests go in the background.")
		}
	}
	d.until("The tests go in the background.")
	d.says(tests, "Working")
	d.until("1 sub-agent works")
	if going, over := d.works(); going != 1 || over != 0 {
		t.Errorf("while the sub-agent works, %d works go and %d are over, want one that goes: %q", going, over, d.tt.Texts())
	}

	child.reply <- testkit.Text("All 214 tests pass.")
	last := d.asked()
	last.wantHolds(t, "All 214 tests pass.")
	last.reply <- testkit.Text("The release is ready.")
	d.until("The release is ready.")
	d.untilGone("1 sub-agent works")
	d.says(tests, "Done All 214 tests pass.")
	d.worked()
}

// menuOf chooses an entry of the menu of the card of the sub-agent named name.
func (d *day) menuOf(name, entry string) {
	d.t.Helper()
	if err := d.tt.RightClick(name); err != nil {
		d.t.Fatal(err)
	}
	d.press(entry)
}

// A person opens a sub-agent while it works, writes to it, and goes back. The message
// reaches the sub-agent alone, and its card says so. One that is done takes a message
// too, and works again with no word of it in the conversation that started it.
func TestAPersonWritesToASubAgent(t *testing.T) {
	const tests = "Run the tests"
	d, _ := newDay(t)
	d.say("Check the release", 0, ui.KeyEnter)
	d.asked().reply <- testkit.ToolCalls(spawns(t, "c1", tests, contract.SpawnModeWait))
	d.asked().runs(t, "a1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")
	d.says(tests, "Working")

	d.press(tests)
	d.until("Task: "+tests, "Sub-agent of Check the release")
	d.say("Skip the slow ones.", 0, ui.KeyEnter)
	d.until("Skip the slow ones.")
	d.write("go", "")
	told := d.asked()
	told.wantHolds(t, "passed", "Skip the slow ones.", "Task: "+tests)
	d.press("Back")
	d.says(tests, "Working You: Skip the slow ones.")
	told.reply <- testkit.Text("The quick tests pass.")
	d.asked().reply <- testkit.Text("The release is ready.")
	d.until("The release is ready.")

	d.press(tests)
	d.until("The quick tests pass.")
	d.say("Now the slow ones.", 0, ui.KeyEnter)
	again := d.asked()
	again.wantHolds(t, "The quick tests pass.", "Now the slow ones.")
	d.press("Back")
	d.says(tests, "Working You: Now the slow ones.")
	d.worked()
	again.reply <- testkit.Text("The slow tests pass.")
	d.says(tests, "Done The slow tests pass.")
}

// A person pauses a sub-agent at its card, lets it go on, and stops it. The Agent that
// waits for it hears that it was stopped.
func TestAPersonHoldsAndStopsASubAgent(t *testing.T) {
	const tests = "Run the tests"
	d, _ := newDay(t)
	d.say("Check the release", 0, ui.KeyEnter)
	d.asked().reply <- testkit.ToolCalls(spawns(t, "c1", tests, contract.SpawnModeWait))
	d.asked().runs(t, "a1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")
	d.says(tests, "Working")

	d.menuOf(tests, "Pause")
	d.write("go", "")
	d.says(tests, "Paused")
	d.menuOf(tests, "Resume")
	d.asked().wantHolds(t, "passed")
	d.says(tests, "Working")
	d.menuOf(tests, "Stop")
	d.says(tests, "Stopped")
	d.asked().reply <- testkit.Text("The tests did not finish.")
	d.until("The tests did not finish.")
	d.says(tests, "Stopped")
}

// The Agent locks a sub-agent as it starts it, so its result answers its task alone. A
// person opens it and has no way to write to it, and stops it there.
func TestAPersonCannotWriteToALockedSubAgent(t *testing.T) {
	const tests, notes = "Run the tests", "Read the changelog"
	locked := func(id, name string) models.ToolCall {
		return toolCall(t, id, contract.ToolSpawn, contract.SpawnArgs{Title: name, Prompt: "Task: " + name, Locked: true})
	}
	d, _ := newDay(t)
	d.say("Check the release", 0, ui.KeyEnter)
	d.asked().reply <- testkit.ToolCalls(locked("c1", tests), locked("c2", notes))
	calls := d.askedOf(tests, notes)
	calls[0].runs(t, "a1", "touch started; until [ -e go ]; do sleep 0.02; done; echo passed")
	d.file("started")

	d.press(tests)
	d.until("Task: "+tests, "The Agent locked this sub-agent, so it takes no messages")
	d.say("Skip the slow ones.", 0, ui.KeyEnter)
	d.write("go", "")
	told := d.asked()
	told.wantHolds(t, "passed", "Task: "+tests)
	if told.holds("Skip the slow ones.") {
		t.Error("a locked sub-agent read what the person typed")
	}
	told.reply <- testkit.Text("All 214 tests pass.")
	d.until("All 214 tests pass.")
	d.press("Back")
	d.says(tests, "Done All 214 tests pass., locked")

	d.press(notes)
	d.until("Task: " + notes)
	d.press("Stop")
	d.press("Back")
	d.says(notes, "Stopped, locked")
	d.asked().reply <- testkit.Text("The release is ready.")
	d.until("The release is ready.")
	d.worked()
}
