package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A conversation whose delete is answered late is let go, and the person stays
// in what they opened meanwhile, with the keyboard.
func TestADeleteAnsweredLateMovesNobody(t *testing.T) {
	for where, c := range map[string]struct {
		leave func(a *App)
		stand paneKind
	}{
		"in Settings":    {func(a *App) { a.panes.showPage(pageKeymap) }, paneSettings},
		"in the search":  {func(a *App) { a.panes.showSearch() }, paneSearch},
		"where they are": {func(*App) {}, paneBody},
		// A card is one of the conversation, and goes with it.
		"on its Context": {func(a *App) { a.ToggleContext() }, paneBody},
	} {
		t.Run(where, func(t *testing.T) {
			r := listedRig(t, false)
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
			r.app.open("s1")
			r.daemon.deleteGate = make(chan struct{})
			r.app.remove("s1")
			c.leave(r.app)
			settle(r.tt)
			close(r.daemon.deleteGate)
			r.until("the conversation is let go", func() bool { return r.app.convs.selected.Peek() == "" })
			r.wantPane("after the delete", c.stand)
		})
	}
}
