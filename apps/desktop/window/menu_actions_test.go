package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// byLetter opens the menu of the text at and chooses the entry of the letter.
func byLetter(t *testing.T, tt *ui.Tester, at string, letter ui.Key) {
	t.Helper()
	rightClicked(t, tt, at).Key(0, letter)
	settle(tt)
	if menuOpen(tt) {
		t.Errorf("the menu of %q still shows after %v", at, letter)
	}
}

// Copy Session ID in the menu of a conversation's row gives its ID, and Delete
// in the header's menu deletes the open conversation at the Daemon.
func TestTheMenusOfAConversationCopyAndDelete(t *testing.T) {
	r := sampledRig(t)
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}, {ID: "s2", Title: "Fix login"}})
	settle(r.tt)
	rightClicked(t, r.tt, "Fix login")
	r.pick("Copy Session ID")
	if got := r.tt.Clipboard(); got != "s2" {
		t.Errorf("Copy Session ID gave %q", got)
	}
	r.pick("More")
	r.tt.Key(0, ui.KeyD)
	r.until("the conversation closes", func() bool { return r.app.convs.selected.Peek() == "" })
	if n := r.daemon.count(func() int { return r.daemon.deleted }); n != 1 {
		t.Errorf("the Daemon was asked to delete %d conversations", n)
	}
}

// Rewind and Fork in the menu of a person's message do what its bar does.
func TestTheMenuOfAMessageGoesBack(t *testing.T) {
	c := newChat(t)
	c.say("first question", "first answer")
	c.say("second question", "second answer")
	r := c.r
	r.tt.Advance(ended)
	byLetter(t, r.tt, "second question", ui.KeyR)
	if got := r.app.draft.back.Peek(); got.before != "u-second question" || got.edits {
		t.Errorf("Rewind picked %+v", got)
	}
	r.app.draft.stayHere()
	settle(r.tt)
	byLetter(t, r.tt, "second question", ui.KeyF)
	r.until("the fork opens", func() bool { return r.app.convs.selected.Peek() == "s1-fork" })
}

// Copy takes a reply as it reads, and Copy as Markdown as the model wrote it.
func TestTheMenuOfAReplyCopies(t *testing.T) {
	r := sampledRig(t)
	for letter, want := range map[ui.Key]string{ui.KeyC: plainText(sampleReply), ui.KeyM: sampleReply} {
		byLetter(t, r.tt, sampleReplyText, letter)
		if got := r.tt.Clipboard(); got != want {
			t.Errorf("%v copied %q, want %q", letter, got, want)
		}
	}
}

// Copy path in the menu of a tool line gives the path as the tool took it.
func TestTheMenuOfAToolLineCopiesItsPath(t *testing.T) {
	r := newPathRig(t)
	rightClicked(t, r.tt, "notes.md")
	r.pick("Copy path")
	if got := r.tt.Clipboard(); got != "notes.md" {
		t.Errorf("Copy path gave %q", got)
	}
}

// The sizes and Move in the menu of a card change the card, from the card
// itself and from a row of it.
func TestTheMenuOfACardSizesAndMovesIt(t *testing.T) {
	for at, name := range map[string]string{"Cost card": cardCost, "costs.csv, spreadsheets": cardFiles} {
		r := usedRig(t, cardFiles)
		is := func(place, size string) {
			t.Helper()
			if got := r.app.prefs.Peek().card(name); got.Place != place || got.Size != size {
				t.Errorf("from %q the card is %+v, want it %s in %s", at, got, size, place)
			}
		}
		byLetter(t, r.tt, at, sizeKeys[cardMedium])
		is(placeSidebar, cardMedium)
		// A medium card has no rows, so the way back is its own menu.
		byLetter(t, r.tt, map[string]string{cardCost: "Cost card", cardFiles: "Files card"}[name], sizeKeys[cardLarge])
		is(placeSidebar, cardLarge)
		byLetter(t, r.tt, at, ui.KeyV)
		is(placeComposer, cardLarge)
		byLetter(t, r.tt, at, ui.KeyV)
		is(placeSidebar, cardLarge)
	}
}

// Reveal in Finder in the menu of a file shows that file.
func TestTheMenuOfAUsedFileRevealsIt(t *testing.T) {
	r := usedRig(t, cardFiles)
	byLetter(t, r.tt, "costs.csv, spreadsheets", ui.KeyF)
	if want := []string{"/Users/sam/dev/gotato/data/costs.csv"}; !slices.Equal(r.revealed, want) {
		t.Errorf("Finder showed %q, want %q", r.revealed, want)
	}
}

// Open log in the menu of a task opens its log, and Stop stops it at the
// Daemon.
func TestTheMenuOfATaskOpensItsLogAndStopsIt(t *testing.T) {
	r := newRig(t)
	var opened []string
	r.app.opener.open = func(path string) { opened = append(opened, path) }
	// [CONCURRENCY] the App's first load of the tasks may still be reading them.
	r.daemon.mu.Lock()
	r.daemon.tasks = []contract.TaskInfo{{ID: "t1", Session: "s1", Command: "npm run dev", Log: "/tmp/t1.log", Running: true, StartedAt: ago(time.Minute)}}
	r.daemon.mu.Unlock()
	r.app.tasks.reload()
	r.until("the tasks load", func() bool { return len(r.app.tasks.Peek()) == 1 })
	r.openPriced()
	r.app.room.overviewShown.Set(true)
	r.app.cards.setCard(CardPref{Name: cardTasks, Place: placeSidebar, Size: cardLarge})
	settle(r.tt)
	byLetter(t, r.tt, "npm run dev, running", ui.KeyO)
	if want := []string{"/tmp/t1.log"}; !slices.Equal(opened, want) {
		t.Errorf("Open log opened %q, want %q", opened, want)
	}
	byLetter(t, r.tt, "npm run dev, running", ui.KeyT)
	r.until("the stop reaches the Daemon", func() bool {
		return r.daemon.count(func() int { return len(r.daemon.stopped) }) == 1
	})
}

// Open in the menu of a Workspace shows its page.
func TestTheMenuOfAWorkspaceOpensIt(t *testing.T) {
	r := spaceSide(t)
	byLetter(t, r.tt, "Taxes", ui.KeyO)
	if !r.app.side.spaceShows("taxes")() || !r.shows("Folders") {
		t.Errorf("Open shows %q", r.tt.Texts())
	}
}
