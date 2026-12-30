package desktop_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// Another program starts a conversation, and the person never opens it: its
// card says what it does, and then what it came to, also in a window opened
// later. Once the person opens it the card is quiet, there too.
func TestACardFollowsAConversationNobodyOpened(t *testing.T) {
	d, again := newDay(t)
	session, err := d.client.NewSession(t.Context(), contract.NewSession{Workspace: d.workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.client.Prompt(t.Context(), session.ID, contract.Prompt{Text: "Sort the photos"}); err != nil {
		t.Fatal(err)
	}
	d.asked().runs(t, "c1", "while [ ! -e go ]; do sleep 0.05; done")
	d.until("Sort the photos", "Running while")
	d.write("go", "")
	d.asked().reply <- testkit.Text("The photos are **sorted**.")
	d.until("Done", "The photos are sorted.")
	d.app.Close()
	d.view = again()
	d.until("Done", "The photos are sorted.")
	d.click("Sort the photos")
	d.until("Fork from here")
	quiet := func(when string) {
		t.Helper()
		if slices.Contains(d.tt.Texts(), "Done") {
			t.Errorf("%s the card still says it is done: %q", when, d.tt.Texts())
		}
	}
	quiet("once it was opened")
	d.app.Close()
	d.view = again()
	d.until("Sort the photos")
	quiet("in a window opened later")
}

// A person forks a whole conversation by the menu of its card, in a window
// opened later. The fork's model is sent all that was said, and the first
// conversation stays.
func TestAPersonForksAWholeConversation(t *testing.T) {
	d, again := newDay(t)
	d.say("Sort the photos", 0, ui.KeyEnter)
	d.asked().reply <- testkit.Text("They are sorted by name.")
	d.until("They are sorted by name.")
	d.over()
	d.app.Close()
	d.view = again()
	// The first window may have looked at the result, so the card need not say Done.
	d.until("Sort the photos")
	if err := d.tt.RightClick("Sort the photos"); err != nil {
		t.Fatal(err)
	}
	// Fork stays disabled while the Daemon still lists the Run as going.
	d.pump("the menu to offer Fork", func() bool {
		fork, ok := d.tt.AccessNamed("Fork")
		return ok && !fork.Disabled
	})
	d.tt.Key(0, ui.KeyF)
	d.opened("Sort the photos (fork)")
	d.until("They are sorted by name.")
	d.say("Now by month", 0, ui.KeyEnter)
	call := d.asked()
	call.wantHolds(t, "Sort the photos", "They are sorted by name.", "Now by month")
	call.reply <- testkit.Text("One folder for each month.")
	d.until("One folder for each month.", "Sort the photos", "Sort the photos (fork)")
}
