package window

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
)

// exchange plays a message, its answer and the end of its Run.
func (k *talk) exchange(message, answer string) {
	k.arrives(message)
	k.says(answer, 0)
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
	k.rest()
}

// goesBack takes the conversation back to the Event kept.
func (k *talk) goesBack(kept uint64) {
	k.feed(core.SessionRewound{Header: k.head(), Kept: kept})
}

// newVersions opens a conversation whose second message was sent anew: the
// first try led to a third message, whose Run ended with the Event left.
func newVersions(t *testing.T) (k *talk, left uint64) {
	t.Helper()
	k = newTalk(t)
	k.exchange("First", "One")
	kept := k.number
	k.exchange("Second", "Two")
	k.exchange("Third", "Three")
	left = k.number
	k.goesBack(kept)
	k.exchange("Second anew", "Two anew")
	return k, left
}

// wants fails unless the window shows each text of want and none of not.
func (k *talk) wants(when string, want, not []string) {
	k.t.Helper()
	for _, text := range want {
		if _, ok := k.tt.Find(text); !ok {
			k.t.Errorf("%s: the window shows no %q: %q", when, text, k.tt.Texts())
		}
	}
	for _, text := range not {
		if _, ok := k.tt.Find(text); ok {
			k.t.Errorf("%s: the window shows %q", when, text)
		}
	}
}

// click clicks what is named label.
func (k *talk) click(label string) {
	k.t.Helper()
	info, ok := k.tt.AccessNamed(label)
	if !ok {
		k.t.Fatalf("no %q: %q", label, k.tt.Texts())
	}
	k.tt.ClickAt(info.Bounds.Center())
	k.rest()
}

// The arrows under a message that was sent anew go to the other version and
// back, and the message stays where it is. Nothing is sent by it.
func TestTheArrowsGoBetweenVersions(t *testing.T) {
	k, _ := newVersions(t)
	k.wants("at first", []string{"Second anew", "2 / 2"}, []string{"Third", "Back to current version"})
	at := place(t, k.tt, "Second anew")
	k.click("Previous version")
	k.wants("the first version", []string{"Second", "Two", "1 / 2", "Back to current version"}, []string{"Second anew"})
	if got := place(t, k.tt, "Second"); math.Abs(float64(got-at)) > 1 {
		t.Errorf("the message moved from %v to %v", at, got)
	}
	k.click("Next version")
	k.wants("back", []string{"Second anew", "2 / 2"}, []string{"Third", "Back to current version"})
	if got := place(t, k.tt, "Second anew"); math.Abs(float64(got-at)) > 1 {
		t.Errorf("the message came back at %v, not at %v", got, at)
	}
	if len(k.daemon.prompts) != 0 {
		t.Errorf("the arrows sent %+v", k.daemon.prompts)
	}
}

// The pill goes back to the conversation as it stands, where the person left
// it, however far they went on in the other version.
func TestThePillGoesBackToTheCurrentVersion(t *testing.T) {
	k, _ := newVersions(t)
	at := place(t, k.tt, "Second anew")
	k.click("Previous version")
	k.tt.Scroll(ui.Point{X: rigWidth/2 + sidebarWidth/2, Y: headerHeight + scrollUp}, 0, scrollUp)
	k.rest()
	k.click("Back to current version")
	k.wants("back", []string{"Second anew", "2 / 2"}, []string{"Third", "Back to current version"})
	if got := place(t, k.tt, "Second anew"); math.Abs(float64(got-at)) > 1 {
		t.Errorf("the message came back at %v, not at %v", got, at)
	}
}

// A message sent in another version goes on from its end, and that version is
// the current one from then on.
func TestAMessageGoesOnWithAnotherVersion(t *testing.T) {
	k, left := newVersions(t)
	k.click("Previous version")
	k.tt.Type("Fourth")
	k.app.send("")
	k.until("the message is sent", func() bool {
		k.daemon.mu.Lock()
		defer k.daemon.mu.Unlock()
		return len(k.daemon.prompts) == 1
	})
	if got := k.daemon.prompts[0]; got.After != "Third" || got.Before != "" {
		t.Errorf("sent %+v, want it after the third message", got)
	}
	k.wants("not yet taken", []string{"Back to current version"}, []string{"Second anew"})
	k.goesBack(left)
	k.exchange("Fourth", "Four")
	k.wantTop("the message", "Fourth")
	k.wants("gone on", nil, []string{"Second anew", "Back to current version"})
}

// While a Run goes the conversation shows as it stands, and the arrows are
// off.
func TestARunShowsTheCurrentVersion(t *testing.T) {
	k, _ := newVersions(t)
	k.click("Previous version")
	k.arrives("From elsewhere")
	k.rest()
	k.wants("a Run goes", []string{"Second anew", "From elsewhere"}, []string{"Third", "Back to current version"})
	if info, ok := k.tt.AccessNamed("Previous version"); !ok || !info.Disabled {
		t.Errorf("the arrow is %+v", info)
	}
}
