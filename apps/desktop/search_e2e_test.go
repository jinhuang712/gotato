package desktop_test

import (
	"regexp"
	"testing"

	"github.com/egoist/mygo/ui"
)

// matchCount is the count the find field of a conversation shows.
var matchCount = regexp.MustCompile(`^(\d+) of (\d+)$`)

// A person searches a new window for what the Agent said in an earlier
// conversation, and the sentence found opens the conversation at that
// reply: the Daemon and the window number the conversation's items alike.
// Each word is found apart: the person's message holds "the" and "world",
// and the reply "The", "the" and "world", so the find stands at the reply's
// first match, the third of five.
func TestASearchOpensTheReplyItFound(t *testing.T) {
	d := newDesk(t)
	c, stop := startDaemon(t, d, scriptedModel(t))
	defer stop()
	v := openWindow(t, c, d)
	v.until("Haiku 5.5")
	v.tt.Type("Greet the world in notes.txt")
	v.tt.Key(0, ui.KeyEnter)
	v.until("Done. The note greets the world.", "Fix the note")
	v.app.Close()

	w := openWindow(t, c, d)
	w.until("Fix the note")
	w.tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	w.tt.Frame()
	w.tt.Type("the world")
	w.until("1 conversation · 5 matches in messages", "The note greets the world.")
	info, ok := w.tt.AccessNamed("The note greets the world.")
	if !ok {
		t.Fatalf("the reply found is not a button; the window shows %q", w.tt.Texts())
	}
	b := info.Bounds
	w.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	w.until("Done. The note greets the world.", " of ")
	for _, text := range w.tt.Texts() {
		if m := matchCount.FindStringSubmatch(text); m != nil {
			if m[1] != "3" || m[2] != "5" {
				t.Errorf("the find stands at %q, want 3 of 5, the reply's first match", text)
			}
			w.app.Close()
			return
		}
	}
	t.Errorf("the find shows no count: %q", w.tt.Texts())
	w.app.Close()
}
