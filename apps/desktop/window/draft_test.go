package window

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
)

func TestLongDraftWrapsAfterComposition(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type(strings.Repeat("写\n", 7))
	settle(r.tt)
	stop := findIn(t, r.tt, "Stop")
	word := strings.Repeat("一段很长的文字", 16)
	r.tt.Compose(word, len([]rune(word)))
	r.tt.Key(0, ui.KeyEnter)
	settle(r.tt)
	findIn(t, r.tt, "Expand composer")
	if r.sentSoFar() != 0 {
		t.Fatal("the candidate sent a message")
	}
	r.tt.Type(word)
	settle(r.tt)
	findIn(t, r.tt, "Collapse composer")
	if after := findIn(t, r.tt, "Stop"); after != stop {
		t.Errorf("Stop moved from %v to %v", stop, after)
	}
	r.tt.Key(0, ui.KeyEnter)
	r.until("the draft is sent", func() bool { return r.sentSoFar() == 1 })
	settle(r.tt)
	findIn(t, r.tt, "Expand composer")
	if got := r.daemon.messages[0].Text; got != strings.Repeat("写\n", 7)+word {
		t.Errorf("sent %q", got)
	}
}

func TestDraftSizeIsChosenForOneMessage(t *testing.T) {
	r := newRig(t)
	r.running()
	toggle := func(name string) {
		t.Helper()
		if err := r.tt.Click(name); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		r.typingAfter(name)
	}
	toggle("Expand composer")
	r.tt.Compose("ni", 2)
	r.tt.Compose("", 0)
	settle(r.tt)
	findIn(t, r.tt, "Collapse composer")
	r.tt.Type("abc")
	settle(r.tt)
	r.app.draft.field.SetTextSelection(1, 2)
	toggle("Collapse composer")
	r.tt.Type("x")
	r.wantDraft("axc")
	r.tt.Key(ui.Cmd, ui.KeyZ)
	r.wantDraft("abc")
	long := strings.Repeat("wrapped text ", 100)
	r.tt.SetClipboard(long)
	r.tt.Key(ui.Cmd, ui.KeyV)
	settle(r.tt)
	findIn(t, r.tt, "Expand composer")
	compact := r.app.draft.field.Bounds().H
	r.tt.Key(ui.Cmd, ui.KeyA)
	r.tt.Key(0, ui.KeyBackspace)
	settle(r.tt)
	r.tt.Key(ui.Cmd, ui.KeyV)
	settle(r.tt)
	r.wantDraft(long)
	findIn(t, r.tt, "Collapse composer")
	if r.app.draft.field.Bounds().H <= compact {
		t.Fatal("a new long draft kept the manual size")
	}
}

func TestLongDraftLeavesRoomForTheQueueAndFiles(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp)
	k.tt.Resize(rigWidth, 400)
	k.pasteImage(pngOf(t, 32, 32, teal))
	k.tt.Type(strings.Repeat("another line\n", 20))
	if len(k.tiles()) != 1 {
		t.Fatal("the draft lost its image")
	}
	findIn(t, k.tt, "Collapse composer")
	if stop := findIn(t, k.tt, "Stop"); stop.Y+stop.H > 400 || findIn(t, k.tt, "text of q1").Y < headerHeight {
		t.Errorf("the editor squeezed the controls out of the window: %v", stop)
	}
}

func TestLongDraftKeepsTheCaretInViewWhenCollapsed(t *testing.T) {
	r := newRig(t)
	r.tt.Type(strings.Repeat("another line\n", 24))
	settle(r.tt)
	if err := r.tt.Click("Collapse composer"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	box := r.app.draft.field.Bounds()
	if caret, active := r.tt.TextCaret(); !active || !box.Contains(caret.Center()) {
		t.Fatalf("caret %v outside collapsed field %v", caret, box)
	}
}

func TestLongDraftStaysOpenWhileReplacingASelection(t *testing.T) {
	r := newRig(t)
	r.tt.Type(strings.Repeat("one\n", 8))
	settle(r.tt)
	r.tt.Key(ui.Cmd, ui.KeyA)
	client := r.tt.TextInputState().Client
	client.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
	settle(r.tt)
	findIn(t, r.tt, "Collapse composer")
	client.ReplaceText(nil, "你")
	settle(r.tt)
	r.wantDraft("你")
	findIn(t, r.tt, "Expand composer")
}

func TestDraftSizeResetsAfterClearingWithAnInputMethod(t *testing.T) {
	r := newRig(t)
	r.tt.Type("replace this")
	if err := r.tt.Click("Expand composer"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.tt.Key(ui.Cmd, ui.KeyA)
	client := r.tt.TextInputState().Client
	client.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
	settle(r.tt)
	findIn(t, r.tt, "Collapse composer")
	client.SetMarkedText(nil, "", ui.TextInputRange{})
	settle(r.tt)
	r.wantDraft("")
	findIn(t, r.tt, "Expand composer")
	r.tt.Type("next")
	settle(r.tt)
	findIn(t, r.tt, "Expand composer")
}

func TestDraftResizeKeepsTypingInOneUndoStep(t *testing.T) {
	r := newRig(t)
	r.running()
	draft := strings.Repeat("row\n", 30)
	r.tt.Type(draft)
	settle(r.tt)
	r.tt.Type("a")
	r.tt.Resize(rigWidth, rigHeight-80)
	r.tt.Frame()
	r.tt.Type("b")
	r.tt.Key(ui.Cmd, ui.KeyZ)
	r.wantDraft(draft)
}

func TestDraftResizeLeavesTheCaretVisible(t *testing.T) {
	r := newRig(t)
	r.running()
	r.tt.Type(strings.Repeat("row\n", 30))
	settle(r.tt)
	r.tt.Resize(rigWidth, rigHeight-80)
	r.tt.Advance(time.Second)
	box := r.app.draft.field.Bounds()
	if caret, active := r.tt.TextCaret(); !active || !box.Contains(caret.Center()) {
		t.Fatalf("caret %v outside resized field %v", caret, box)
	}
}
