package window

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// waiting is the Event that says a message of the person waits.
func waiting(head core.Header, id models.MessageID, text string) core.MessageQueued {
	message := models.UserMessage(text)
	message.ID = id
	return core.MessageQueued{Header: head, Message: message, Source: core.MessageSourceFollowUp}
}

// newQueue opens a conversation whose Run goes, with a message queued from
// each source: q1, q2 and so on.
func newQueue(t *testing.T, sources ...core.MessageSource) *talk {
	t.Helper()
	k := newTalk(t)
	k.asks("A task")
	for i, source := range sources {
		id := models.MessageID(fmt.Sprint("q", i+1))
		queued := waiting(k.head(), id, "text of "+string(id))
		queued.Source = source
		k.feed(queued)
	}
	k.rest()
	return k
}

// pressOn clicks the button named label of the queued message id.
func (k *talk) pressOn(id, label string) {
	k.t.Helper()
	line, ok := k.tt.Find("text of " + id)
	if !ok {
		k.t.Fatalf("no line of %s: %q", id, k.tt.Texts())
	}
	for _, info := range k.tt.AccessAll() {
		if info.Name == label && info.Bounds.Y < line.Y+line.H && line.Y < info.Bounds.Y+info.Bounds.H {
			k.tt.MoveTo(line.Center())
			k.tt.ClickAt(info.Bounds.Center())
			return
		}
	}
	k.t.Fatalf("%s has no %q", id, label)
}

// asked waits until the Daemon was asked to take n messages back, and
// answered.
func (k *talk) asked(n int) []string {
	k.t.Helper()
	var got []string
	k.until("the Daemon is asked", func() bool {
		k.daemon.mu.Lock()
		defer k.daemon.mu.Unlock()
		got = append(got[:0], k.daemon.withdrawn...)
		return len(got) >= n
	})
	return got
}

// Edit takes a queued message back into the composer, over what the person is
// typing, and Remove takes it back for good.
func TestAQueuedMessageIsTakenBack(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp)
	k.tt.Type("more")
	k.pressOn("q2", "Edit")
	k.asked(1)
	k.until("the text is in the composer", func() bool { return k.app.draft.Peek() == "text of q2\n\nmore" })
	k.pressOn("q1", "Remove")
	if got := k.asked(2); got[0] != "q2" || got[1] != "q1" {
		t.Errorf("the Daemon was asked for %q", got)
	}
	k.rest()
	if got := k.app.draft.Peek(); got != "text of q2\n\nmore" {
		t.Errorf("the composer holds %q", got)
	}
}

// A right click on a queued message edits it or removes it, and one on a
// message that interrupts opens no menu.
func TestTheMenuOfAQueuedMessage(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceFollowUp, core.MessageSourceInterrupt)
	rightClicked(t, k.tt, "text of q2")
	k.tt.Key(0, ui.KeyE)
	k.asked(1)
	k.until("the text is in the composer", func() bool { return k.app.draft.Peek() == "text of q2" })
	rightClicked(t, k.tt, "text of q1")
	k.tt.Key(0, ui.KeyR)
	if got := k.asked(2); got[0] != "q2" || got[1] != "q1" {
		t.Errorf("the Daemon was asked for %q", got)
	}
	rightClicked(t, k.tt, "text of q3")
	if menuOpen(k.tt) {
		t.Error("a message that interrupts has a menu")
	}
}

// Edit brings the files of a message back with its text.
func TestAQueuedMessageComesBackWithItsFiles(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer)
	file := contract.Attachment{Label: "File #1", Path: "/tmp/a.txt", Note: "text, 1 KB"}
	k.daemon.back = contract.Withdrawn{Text: "read [File #1]", Attachments: []contract.Attachment{file}}
	k.pressOn("q1", "Edit")
	k.until("the file is in the composer", func() bool {
		got := k.carried(k.app.draft.Peek())
		return len(got) == 1 && got[0].Path == file.Path
	})
}

// A message the Agent took first is in the conversation, so nothing is said
// and nothing is put in the composer.
func TestAMessageTakenFirstIsNoProblem(t *testing.T) {
	k := newQueue(t, core.MessageSourceSteer)
	k.daemon.refuse = &client.Error{Code: string(models.CodeInvalidState), Message: "the message does not wait"}
	k.pressOn("q1", "Edit")
	k.asked(1)
	k.rest()
	if cv := k.app.convs.byID["s1"]; cv.problem.Peek() != "" || k.app.draft.Peek() != "" {
		t.Errorf("the window says %q, and the composer holds %q", cv.problem.Peek(), k.app.draft.Peek())
	}
}

// The buttons show with the pointer on their line alone, in the place of the
// note, and a message that interrupts has none.
func TestTheButtonsOfTheQueue(t *testing.T) {
	k := newQueue(t, core.MessageSourceInterrupt, core.MessageSourceFollowUp)
	count := 0
	for _, info := range k.tt.AccessAll() {
		if info.Name == "Remove" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d messages can be removed, want the one that waits", count)
	}
	line := place(t, k.tt, "text of q2")
	k.tt.MoveTo(ui.Point{X: rigWidth / 2, Y: line + 1})
	k.rest()
	if got := place(t, k.tt, "text of q2"); got != line {
		t.Errorf("the line moved from %v to %v", line, got)
	}
}
