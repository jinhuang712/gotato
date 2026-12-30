package window

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// noteOn is a comment on a line of a file of the conversation's folder.
func noteOn(name string, line int, text string) lineNote {
	return lineNote{spot: lineSpot{path: filepath.Join(workFolder, name), no: line}, quote: "\tline of " + name, text: text}
}

// The Agent reads under what the person wrote where each comment is, the line, and
// what they say of it.
func TestCommentsAsWords(t *testing.T) {
	old := noteOn("chat.go", 7, "Why was this removed?")
	old.spot.old = true
	excerpt := lineNote{spot: lineSpot{path: "/elsewhere/a.go", at: 3}, text: "Not here."}
	short := func(path string) string { return strings.TrimPrefix(path, workFolder+"/") }
	got := withNotesText("Two things:\n", []lineNote{noteOn("window/chat.go", 13, "This is nil at first.\nMake it here."), old, excerpt}, short)
	want := "Two things:\n\nwindow/chat.go:13\n> line of window/chat.go\nThis is nil at first.\nMake it here.\n\n" +
		"chat.go:7 (before the change)\n> line of chat.go\nWhy was this removed?\n\n/elsewhere/a.go\nNot here."
	if got != want {
		t.Errorf("the message is\n%s\nwant\n%s", got, want)
	}
	if got := withNotesText("as it is\n", nil, short); got != "as it is\n" {
		t.Errorf("a message with no comments is %q", got)
	}
}

// The comments of a file stand by line, one to a line, and one with no words goes.
func TestCommentsStandByLine(t *testing.T) {
	d := newDraft()
	for _, n := range []lineNote{noteOn("b.go", 9, "nine"), noteOn("a.go", 5, "five"), noteOn("b.go", 2, "two"), noteOn("a.go", 5, " five again\n"), noteOn("b.go", 9, " "), noteOn("c.go", 1, "")} {
		d.comment(n)
	}
	var got []string
	for _, n := range d.notes.Peek() {
		got = append(got, n.text)
	}
	if want := []string{"two", "five again"}; !slices.Equal(got, want) {
		t.Errorf("the comments are %q, want %q", got, want)
	}
}

// Comments alone are a message. They go once, and come back in words when the Daemon
// refuses them.
func TestCommentsAreSent(t *testing.T) {
	k := newTalk(t)
	k.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Workspace: workFolder}})
	k.app.draft.comment(noteOn("window/chat.go", 13, "Make it here."))
	settle(k.tt)
	if err := k.tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	const want = "window/chat.go:13\n> line of window/chat.go\nMake it here."
	if got := k.sentPrompts(1); got[0].Text != want {
		t.Errorf("sent %q, want %q", got[0].Text, want)
	}
	if n := len(k.app.draft.notes.Peek()); n != 0 {
		t.Errorf("%d comments stay in the draft", n)
	}
	k.daemon.refuse = errRefused
	k.app.draft.comment(noteOn("window/chat.go", 13, "Make it here."))
	k.say("Please:", 0)
	k.until("the refused message is back", func() bool { return k.app.draft.Peek() != "" })
	if got := k.app.draft.Peek(); got != "Please:\n\n"+want {
		t.Errorf("the refused message came back as %q", got)
	}
}

// Comments stay with their conversation, and a window that opens anew finds them as
// words of the draft.
func TestCommentsStayWithTheirConversation(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "window.json")
	r := newDraftRig(t, prefs, []contract.SessionInfo{{ID: "s1", Title: "Alpha", Workspace: workFolder}, {ID: "s2", Title: "Beta"}})
	r.app.open("s1")
	r.app.draft.comment(noteOn("chat.go", 13, "Make it here."))
	r.app.open("s2")
	if n := len(r.app.draft.notes.Peek()); n != 0 {
		t.Errorf("another conversation holds %d comments", n)
	}
	r.app.open("s1")
	if n := len(r.app.draft.notes.Peek()); n != 1 || r.app.draft.Peek() != "" {
		t.Errorf("back in the conversation there are %d comments beside %q", n, r.app.draft.Peek())
	}
	r.app.drafts.flush(r.app.draft, &r.app.handing)
	again := newDraftRig(t, prefs, []contract.SessionInfo{{ID: "s1", Title: "Alpha", Workspace: workFolder}})
	again.app.open("s1")
	if got, want := again.app.draft.Peek(), workFolder+"/chat.go:13\n> line of chat.go\nMake it here."; got != want {
		t.Errorf("a new window holds %q, want %q", got, want)
	}
}
