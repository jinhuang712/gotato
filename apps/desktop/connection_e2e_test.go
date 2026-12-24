package desktop_test

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// Another Client deletes the conversation that is open. The window lets it go,
// says so, and keeps what the person was typing.
func TestAnotherClientDeletesTheOpenConversation(t *testing.T) {
	d := newDesk(t)
	c, stop := startDaemon(t, d, testkit.NewFakeModel(testkit.Text("The first answer.")))
	defer stop()
	v := openWindow(t, c, d)
	defer v.app.Close()
	v.until("Haiku 5.5")
	v.tt.Type("a question")
	v.tt.Key(0, ui.KeyEnter)
	v.until("The first answer.")
	v.tt.Type("half a thought")
	v.untilGone("Working")
	sessions, err := c.Sessions(t.Context())
	if err != nil || len(sessions) != 1 {
		t.Fatalf("the Daemon lists %+v (%v), want the one conversation", sessions, err)
	}
	testkit.Eventually(t, "the Daemon to delete a conversation that rests", func() bool { return c.Delete(t.Context(), sessions[0].ID) == nil })
	v.until("The conversation was deleted.")
	v.untilGone("The first answer.")
	if !slices.ContainsFunc(v.tt.AccessAll(), func(i ui.AccessInfo) bool { return i.Value == "half a thought" }) {
		t.Error("the composer lost what the person was typing")
	}
	if v.shows("Reconnecting") {
		t.Errorf("the window still waits for a conversation that is gone: %q", v.tt.Texts())
	}
}

// heldNotices is a Daemon whose notices the window asks for only once let is
// closed.
type heldNotices struct {
	*window.Remote

	let chan struct{}
}

func (h heldNotices) Notices(ctx context.Context, open func(), fn func(contract.Notice)) error {
	<-h.let
	return h.Remote.Notices(ctx, open, fn)
}

// A conversation that another Client makes while the window connects is listed.
func TestAChangeAsTheWindowConnectsIsListed(t *testing.T) {
	d := newDesk(t)
	c, stop := startDaemon(t, d, testkit.NewFakeModel())
	defer stop()
	v := &view{t: t, posts: make(chan func(), 1024)}
	held := heldNotices{window.NewRemote(c), make(chan struct{})}
	v.app = window.New(window.Config{Backend: held, Post: func(fn func()) { v.posts <- fn }, Home: d.data, Workspace: d.workspace})
	defer v.app.Close()
	v.tt = ui.NewTester(v.app.View, e2eWidth, e2eHeight)
	v.app.Start()
	made, err := c.NewSession(t.Context(), contract.NewSession{Workspace: d.workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Rename(t.Context(), made.ID, "Made meanwhile"); err != nil {
		t.Fatal(err)
	}
	close(held.let)
	v.until("Made meanwhile")
}
