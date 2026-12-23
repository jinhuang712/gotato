package window

import (
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// sentSoFar counts what the window sent: the first messages of new
// conversations, and what was queued during a Run.
func (r *rig) sentSoFar() int {
	return r.daemon.count(func() int { return len(r.daemon.prompts) + len(r.daemon.created) + len(r.daemon.messages) })
}

// Text composed through an input method goes in at the caret, and is sent with
// the text around it by the Enter after the one that picked the candidate.
func TestComposedTextIsSentAsItWasMeant(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type("改 README")
	for range "README" {
		r.tt.Key(0, ui.KeyLeft)
	}
	r.tt.Compose("wen jian", 8)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if got := r.app.draft.Peek(); got != "改 README" || r.sentSoFar() != 0 {
		t.Fatalf("while composing the composer holds %q and %d messages were sent", got, r.sentSoFar())
	}
	r.tt.Type("文件 ")
	r.tt.Frame()
	if got := r.app.draft.Peek(); got != "改 文件 README" {
		t.Fatalf("the composer holds %q", got)
	}
	r.tt.Key(0, ui.KeyEnter)
	r.until("the message is sent", func() bool { return r.sentSoFar() == 1 })
	if got := r.daemon.messages[0].Text; got != "改 文件 README" {
		t.Errorf("the message says %q", got)
	}
}

// While an input method composes, no key of the composer acts: Command+Enter
// sends nothing, and Escape gives the composed text up and leaves the Run going.
func TestKeysWhileComposingLeaveTheRunAndTheDraft(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type("then ")
	r.tt.Compose("ni", 2)
	r.tt.Key(ui.Cmd, ui.KeyEnter)
	r.tt.Key(ui.Alt, ui.KeyPeriod)
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if got := r.app.draft.Peek(); !strings.HasPrefix(got, "then ") || r.sentSoFar() != 0 {
		t.Errorf("the composer holds %q and %d messages were sent", got, r.sentSoFar())
	}
	if n := r.daemon.count(func() int { return r.daemon.aborts }); n != 0 {
		t.Errorf("Escape stopped the Run %d times while text was composed", n)
	}
}

// The composer edits as a text field of the system does: the caret moves by
// letter, word and line, a word is deleted at once, an undo brings it back, and
// a paste goes in at the caret with its lines. The keys are those of the system
// the test runs on.
func TestTheComposerEditsText(t *testing.T) {
	r := newRig(t)
	word, line, lineStart, lineEnd := ui.Alt, ui.Cmd, ui.KeyLeft, ui.KeyRight
	if runtime.GOOS != "darwin" {
		word, line, lineStart, lineEnd = ui.Ctrl, 0, ui.KeyHome, ui.KeyEnd
	}
	holds := func(want string) {
		t.Helper()
		r.tt.Frame()
		if got := r.app.draft.Peek(); got != want {
			t.Errorf("the composer holds %q, want %q", got, want)
		}
	}
	r.tt.Type("fix the test")
	r.tt.Key(word, ui.KeyBackspace)
	holds("fix the ")
	r.tt.Key(ui.Cmd, ui.KeyZ)
	holds("fix the test")
	r.tt.Key(line, lineStart)
	r.tt.Type("now ")
	holds("now fix the test")
	r.tt.Key(word, ui.KeyRight)
	r.tt.SetClipboard(",\nplease,")
	r.tt.Key(ui.Cmd, ui.KeyV)
	holds("now fix,\nplease, the test")
	r.tt.Key(0, ui.KeyUp)
	r.tt.Key(line, lineEnd)
	r.tt.Type(" it")
	holds("now fix, it\nplease, the test")
}

// The ninth row opens room to write. Erasing just that row keeps it open.
func TestTheComposerGrowsToEightLines(t *testing.T) {
	r := newRig(t)
	height := func(lines int) float32 {
		t.Helper()
		r.app.draft.write(strings.Repeat("line\n", lines-1) + "line")
		settle(r.tt)
		return r.app.draft.field.Bounds().H
	}
	one, two, eight := height(1), height(2), height(8)
	nine, twenty := height(9), height(20)
	if step := two - one; step <= 0 || eight-one < step*(composerLines-1)-1 || eight-one > step*(composerLines-1)+1 {
		t.Errorf("1, 2 and 8 lines are %v, %v and %v points high", one, two, eight)
	}
	backToEight, five := height(8), height(5)
	if nine <= eight || twenty != nine || backToEight != nine || five != nine {
		t.Fatalf("editor at 8, 9, 20, 8 and 5 rows: %v, %v, %v, %v, %v", eight, nine, twenty, backToEight, five)
	}
	if four := height(4); four >= eight || height(8) != eight {
		t.Fatalf("editor did not return to compact at four rows (%v)", four)
	}
}

// A quote is an edit of the draft: undoing it gives back what the person had
// typed.
func TestAQuoteCanBeUndone(t *testing.T) {
	r := newRig(t)
	r.tt.Type("my question")
	settle(r.tt)
	r.app.quote("what it said")
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "> what it said\n\nmy question" {
		t.Fatalf("the draft is %q", got)
	}
	r.tt.Key(ui.Cmd, ui.KeyZ)
	settle(r.tt)
	if got := r.app.draft.Peek(); got != "my question" {
		t.Errorf("after undoing the quote the draft is %q", got)
	}
}
