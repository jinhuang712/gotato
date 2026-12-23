package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// starts sends a message as arrives does, with Events that the Daemon keeps, and
// sends again to a window that comes back.
func (k *talk) starts(text string) {
	k.t.Helper()
	k.run++
	k.feed(core.RunStarted{Header: k.head()})
	m := models.UserMessage(text)
	m.ID = models.MessageID(text)
	k.feed(core.MessageCommitted{Header: k.head(), Message: m, Source: "prompt"})
	k.rest()
}

// opens opens a conversation and draws it once its history is read.
func (k *talk) opens(id string) *conversation {
	k.t.Helper()
	k.app.open(id)
	cv := k.app.convs.byID[id]
	k.pump("the history of "+id+" is read", func() bool { return cv.read.Peek() })
	k.tt.Frame()
	return cv
}

// A person may leave as the answer begins and the work folds away: nothing that
// was to move the stream still does once it is gone.
func TestLeavingAsTheAnswerBegins(t *testing.T) {
	k := newTalk(t)
	k.asks("A question")
	k.works(2)
	k.feed(core.TextDelta{Header: k.head(), MessageID: "answer", Text: "Done."})
	k.feed(core.RunEnded{Header: k.head(), Status: core.RunStatusCompleted})
	k.tt.Frame()
	k.app.startNew()
	k.tt.Frame()
	k.tt.Advance(2 * foldTime)
	if k.shows("Done.") {
		t.Errorf("the conversation still shows: %q", k.tt.Texts())
	}
}

// A conversation at rest that was left with its last message at the top of the
// view, and room under the short answer, comes back so.
func TestTheMessageAtTheTopIsThereOnTheWayBack(t *testing.T) {
	k := newTalk(t)
	k.starts("First question")
	k.answers("A short answer")
	k.starts("Second question")
	k.answers("A short answer")
	k.wantTop("before leaving", "Second question")
	k.app.startNew()
	k.rest()
	if cv := k.app.convs.byID["s1"]; cv.feed != nil {
		t.Fatal("the conversation was not let go")
	}
	if k.opens("s1").stands.on.Peek() {
		t.Error("the stream glides to a message that was there before")
	}
	k.rest()
	k.wantTop("back at rest", "Second question")
}

// A conversation whose Run goes comes back where it was left. Its message did not
// arrive just now, so the stream is not on its way to it.
func TestARunIsWhereItWasLeftOnTheWayBack(t *testing.T) {
	k := newTalk(t)
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Another"}})
	k.starts("First question")
	k.answers("A short answer")
	k.starts("Second question")
	k.wantTop("before leaving", "Second question")
	k.opens("s2")
	k.rest()
	if k.opens("s1").stands.on.Peek() {
		t.Error("the stream glides to a message that was there before")
	}
	k.rest()
	k.wantTop("back during the Run", "Second question")
}
