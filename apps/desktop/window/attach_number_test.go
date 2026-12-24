package window

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A draft goes with the person from one conversation to another, and is sent with
// the numbers it has, since the Daemon numbers a file anew whose number the
// conversation gave another. One that comes back has the next number in the draft,
// so that the composer and the conversation name no two files alike.
func TestAFileIsSentWithTheNumberItHas(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	r.app.handing.handPaths([]string{path("new.png"), path("notes.txt")})
	r.tt.Frame()
	r.tt.Type(" and [Image #1]")
	r.wantDraft("[Image #1] [File #2] and [Image #1]")
	r.running()
	r.feed(committed("[Image #1]", contract.Attachment{Label: "Image #1", Path: path("old.png")}))
	r.wantDraft("[Image #1] [File #2] and [Image #1]")
	r.refuse(errRefused)
	r.tt.Key(0, ui.KeyEnter)
	sent := func() (n int) { return r.daemon.count(func() int { return len(r.daemon.messages) }) }
	r.until("the message comes back", func() bool { return sent() == 1 && r.app.draft.Peek() != "" })
	r.wantDraft("[Image #3] [File #2] and [Image #3]")
	r.refuse(nil)
	r.tt.Key(0, ui.KeyEnter)
	r.until("the message is sent", func() bool { return sent() == 2 })
	for i, label := range []string{"Image #1", "Image #3"} {
		m, want := r.daemon.messages[i], []contract.Attachment{{Label: label, Path: path("new.png")}, {Label: "File #2", Path: path("notes.txt")}}
		if m.Text != "["+label+"] [File #2] and ["+label+"]" || !slices.EqualFunc(m.Attachments, want, func(x, y contract.Attachment) bool { return x.Label == y.Label && x.Path == y.Path }) {
			t.Errorf("sent %q with %+v, want the files %+v", m.Text, m.Attachments, want)
		}
	}
}

// An earlier message that is changed and sent in its own place keeps the numbers
// of its files.
func TestAnEditedMessageKeepsItsNumbers(t *testing.T) {
	r := newRig(t)
	r.running()
	file := contract.Attachment{Label: "Image #1", Path: filepath.Join(t.TempDir(), "old.png")}
	r.feed(committed("See [Image #1]", file))
	ended := core.NewHeader("s1", "run-1", 0)
	ended.Number = 3
	r.feed(core.RunEnded{Header: ended, Status: core.RunStatusCompleted})
	settle(r.tt)
	if err := r.tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	r.tt.Key(0, ui.KeyEnter)
	r.until("the message is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 1 })
	if p := r.daemon.prompts[0]; p.Text != "See [Image #1]" || len(p.Attachments) != 1 || p.Attachments[0].Label != "Image #1" {
		t.Errorf("sent %q with %+v", p.Text, p.Attachments)
	}
}

// A message that arrives under other numbers than it was sent with is still the
// one that was sent from here, and its image keeps the picture it had.
func TestAMessageNumberedAnewIsTheOneSent(t *testing.T) {
	r := newRig(t)
	r.running()
	r.pasteImage(pngOf(t, 4, 4, teal))
	r.say("", 0)
	r.until("the message is sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.messages) }) == 1 })
	if len(r.app.handing.sent) != 1 {
		t.Fatal("the files of the message are not kept until it arrives")
	}
	r.feed(committed("[Image #4]", contract.Attachment{Label: "Image #4", Path: filepath.Join(t.TempDir(), "pasted-1.png")}))
	settle(r.tt)
	if len(r.app.handing.sent) != 0 {
		t.Error("the message arrived and still counts as sent")
	}
}
