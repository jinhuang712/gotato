package desktop_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// heldModel answers every request with one text, once the test lets it: an
// error sent on release fails the request in its place.
func heldModel(release <-chan error) models.Model {
	return testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		select {
		case err := <-release:
			if err != nil {
				return nil, err
			}
			return testkit.Text("The note is sorted."), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
}

// listed waits until the Daemon lists a Session titled title for which ok
// holds, and returns it.
func listed(t *testing.T, c *client.Client, title string, ok func(contract.SessionInfo) bool) contract.SessionInfo {
	t.Helper()
	var found contract.SessionInfo
	testkit.Eventually(t, "the Daemon to list "+title+" so", func() bool {
		sessions, err := c.Sessions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(sessions, func(s contract.SessionInfo) bool { return s.Title == title && ok(s) })
		if at >= 0 {
			found = sessions[at]
		}
		return at >= 0
	})
	return found
}

// task types a task into an empty conversation and leaves the conversation,
// so that its card and not its page says how it goes.
func (v *view) task(text string) {
	v.t.Helper()
	v.tt.Type(text)
	v.tt.Key(0, ui.KeyEnter)
	v.until(text)
	if err := v.tt.Click("New conversation"); err != nil {
		v.t.Fatal(err)
	}
}

// The card of a conversation the person is not looking at says what the
// Daemon says of its Session: that its Run goes, that it ended and what it
// answered, and that it failed. Looking at the conversation ends the news.
func TestTheSidebarSaysWhatTheDaemonSays(t *testing.T) {
	d := newDesk(t)
	release := make(chan error)
	c, stop := startDaemon(t, d, heldModel(release))
	defer stop()
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")

	v.task("Sort the note")
	if s := listed(t, c, "Sort the note", func(s contract.SessionInfo) bool { return s.Running }); s.Last != nil {
		t.Errorf("the Daemon says a Session that runs ended: %+v", s.Last)
	}
	v.until("Sort the note", "Running", "Working")

	release <- nil
	done := listed(t, c, "Sort the note", func(s contract.SessionInfo) bool { return !s.Running && s.Last != nil })
	if done.Last.Status != "completed" || done.Last.Reply != "The note is sorted." {
		t.Fatalf("the Daemon says the Run ended as %+v", done.Last)
	}
	v.until("Done", done.Last.Reply)
	if v.shows("Running") {
		t.Errorf("the card of a Run that ended still says it runs: %q", v.tt.Texts())
	}
	if err := v.tt.Click("Sort the note"); err != nil {
		t.Fatal(err)
	}
	v.untilGone("Done")
	if err := v.tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}

	v.task("Check the note")
	listed(t, c, "Check the note", func(s contract.SessionInfo) bool { return s.Running })
	v.until("Running")
	release <- errors.New("the provider is down")
	failed := listed(t, c, "Check the note", func(s contract.SessionInfo) bool { return !s.Running && s.Last != nil })
	if failed.Last.Status != "failed" || failed.Last.Error != string(models.CodeModelFailure) {
		t.Fatalf("the Daemon says the Run ended as %+v", failed.Last)
	}
	v.until("Failed", "The model could not answer.")
	if v.shows("Running") {
		t.Errorf("the card of a Run that failed still says it runs: %q", v.tt.Texts())
	}
}

// A Run the person stopped is no news: once the Daemon says it was canceled,
// its card says neither that it runs nor that it is done or failed.
func TestAStoppedRunIsNoNewsInTheSidebar(t *testing.T) {
	d := newDesk(t)
	release := make(chan error)
	c, stop := startDaemon(t, d, heldModel(release))
	defer stop()
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")

	v.task("Sort the note")
	running := listed(t, c, "Sort the note", func(s contract.SessionInfo) bool { return s.Running })
	v.until("Running")
	if err := c.Abort(context.Background(), running.ID); err != nil {
		t.Fatal(err)
	}
	stopped := listed(t, c, "Sort the note", func(s contract.SessionInfo) bool { return !s.Running && s.Last != nil })
	if stopped.Last.Status != "canceled" {
		t.Fatalf("the Daemon says the stopped Run ended as %+v", stopped.Last)
	}
	v.untilGone("Running")
	if v.shows("Done") || v.shows("Failed") {
		t.Errorf("the card of a stopped Run says it has news: %q", v.tt.Texts())
	}
}
