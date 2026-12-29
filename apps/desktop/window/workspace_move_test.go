package window

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// fakeMoves are the changes of folder the fake Daemon was asked for.
type fakeMoves struct {
	mu    sync.Mutex
	asked []contract.SetSessionWorkspace
	// refuse, when a test sets it, is how the Daemon refuses a change, and
	// gate holds its answer back until the test closes it.
	refuse error
	gate   chan struct{}
}

func (f *fakeMoves) list() []contract.SetSessionWorkspace {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func (d *fakeDaemon) SetSessionWorkspace(_ context.Context, session string, w contract.SetSessionWorkspace) (contract.SessionInfo, error) {
	f := &d.moves
	f.mu.Lock()
	f.asked = append(f.asked, w)
	refuse, gate := f.refuse, f.gate
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if refuse != nil {
		return contract.SessionInfo{}, refuse
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.listed {
		if d.listed[i].ID == session {
			d.listed[i].Workspace = w.Workspace
			return d.listed[i], nil
		}
	}
	return contract.SessionInfo{ID: session, Workspace: w.Workspace}, nil
}

// moveRig is a rig on the conversation "Fix login" in alpha, with the sidebar
// hidden so that the words of the header and of the panel stand alone.
func moveRig(t *testing.T) *rig {
	t.Helper()
	r := spaceSide(t)
	r.app.ToggleSidebar()
	r.app.open("s1")
	settle(r.tt)
	return r
}

// A click on the folder under the title opens the panel, and a folder picked
// there is where the conversation works: the header and the sidebar say so at
// once, and the next conversation keeps its own place.
func TestAConversationMovesToAnotherFolder(t *testing.T) {
	r := moveRig(t)
	next := r.app.workspace.Peek()
	r.press("~/alpha")
	if !r.tt.Focused("alpha") {
		t.Error("the row of the folder in use does not have the focus")
	}
	r.press("beta")
	r.pump("the Daemon is asked", func() bool { return len(r.daemon.moves.list()) == 1 })
	if got, want := r.daemon.moves.list()[0], (contract.SetSessionWorkspace{Workspace: betaDir}); got != want {
		t.Errorf("the Daemon was asked for %+v, want %+v", got, want)
	}
	if !r.shows("~/beta") || r.shows("Choose folder…") || !r.typing() {
		t.Errorf("after the pick the window shows %q, typing %t", r.tt.Texts(), r.typing())
	}
	if got := r.app.workspace.Peek(); got != next {
		t.Errorf("the next conversation works in %q, want %q as before", got, next)
	}
	r.app.ToggleSidebar()
	settle(r.tt)
	r.wantSide("after the pick", "Taxes", "Sort the receipts", "Find the forms", "Boat", "Garden", "beta", "Zebra", "Fix login", "Old news")
}

// No folder is a place of its own, for a conversation and for the next one,
// and not the home folder.
func TestAConversationWorksInNoFolder(t *testing.T) {
	r := moveRig(t)
	r.press("~/alpha")
	r.press(noFolder)
	r.pump("the Daemon is asked", func() bool { return len(r.daemon.moves.list()) == 1 })
	if got, want := r.daemon.moves.list()[0], (contract.SetSessionWorkspace{Detach: true}); got != want {
		t.Errorf("the Daemon was asked for %+v, want %+v", got, want)
	}
	if got := r.app.folder(); got != noFolder {
		t.Errorf("the header says %q", got)
	}
	r.app.workspace.Set(alphaDir)
	r.app.startNewIn("")
	settle(r.tt)
	r.say("Think with me", 0)
	r.pump("the Session is made", func() bool { return r.daemon.count(func() int { return len(r.daemon.created) }) > 0 })
	if got := r.daemon.created[0].Workspace; got != "" {
		t.Errorf("the next conversation was made in %q, want no folder", got)
	}
}

// A change the Daemon refuses is said over the composer, and the header shows
// where the conversation still works.
func TestAMoveTheDaemonRefuses(t *testing.T) {
	for _, c := range []struct {
		err  error
		says string
	}{
		{&client.Error{Code: "busy", Message: "host: session has a run in flight"}, "The folder did not change, since a task runs. Pick it again once the task ends."},
		{&client.Error{Code: "invalid_argument", Message: "the folder is gone"}, "The folder did not change: the folder is gone"},
	} {
		r := moveRig(t)
		r.daemon.moves.refuse = c.err
		r.press("~/alpha")
		r.press("beta")
		r.until("the refusal shows", func() bool { return r.shows(c.says) && r.shows("~/alpha") })
	}
}

// A message sent right after a pick waits for the change, so its Run goes in
// the folder picked.
func TestAMessageWaitsForTheMove(t *testing.T) {
	r := moveRig(t)
	r.daemon.moves.gate = make(chan struct{})
	r.press("~/alpha")
	r.press("beta")
	r.pump("the Daemon is asked", func() bool { return len(r.daemon.moves.list()) == 1 })
	r.say("Go on here", 0)
	prompts := func() int { return r.daemon.count(func() int { return len(r.daemon.prompts) }) }
	settle(r.tt)
	if prompts() != 0 {
		t.Fatal("the message went before the folder changed")
	}
	close(r.daemon.moves.gate)
	r.pump("the message is sent", func() bool { return prompts() == 1 })
}

// So does one sent in place of an earlier message, and the message after it
// does not overtake it.
func TestAMessageSentAnewWaitsForTheMove(t *testing.T) {
	r := moveRig(t)
	r.daemon.moves.gate = make(chan struct{})
	r.press("~/alpha")
	r.press("beta")
	r.pump("the Daemon is asked", func() bool { return len(r.daemon.moves.list()) == 1 })
	r.app.draft.back.Set(goingBack{key: "m1", before: "m1"})
	r.say("Take this instead", 0)
	r.say("And then this", 0)
	settle(r.tt)
	if n := r.daemon.count(func() int { return len(r.daemon.prompts) }); n != 0 {
		t.Fatal("a message went before the folder changed")
	}
	close(r.daemon.moves.gate)
	r.pump("both are sent", func() bool { return r.daemon.count(func() int { return len(r.daemon.prompts) }) == 2 })
	if first := r.daemon.prompts[0]; first.Text != "Take this instead" || first.Before != "m1" {
		t.Errorf("the first message sent is %+v", first)
	}
}

// While a Run goes the panel offers no other place and says why, and still
// shows the folder in Finder.
func TestAFolderStaysWhileARunGoes(t *testing.T) {
	r := moveRig(t)
	var shown []string
	r.app.opener.reveal = func(path string) { shown = append(shown, path) }
	started := core.NewHeader("s1", "r1", 0)
	started.Number = 1
	r.feed(core.RunStarted{Header: started})
	r.until("the Run goes", r.app.convs.running)
	r.press("~/alpha")
	if !r.shows("The folder can change once the task ends.") {
		t.Errorf("the panel shows %q", r.tt.Texts())
	}
	for _, off := range []string{"Taxes", "beta", noFolder, "New Workspace…"} {
		if row, ok := r.tt.AccessNamed(off); ok && !row.Disabled {
			t.Errorf("%q can be picked while a Run goes", off)
		}
	}
	r.press("Reveal in Finder")
	if !slices.Equal(shown, []string{alphaDir}) || len(r.daemon.moves.list()) != 0 {
		t.Errorf("shown %q, moved %+v", shown, r.daemon.moves.list())
	}
}

// A folder picked with the system's dialog, and a Workspace made from the
// panel, are where the open conversation works.
func TestAConversationMovesToAPlaceOfOnesOwn(t *testing.T) {
	r := moveRig(t)
	r.press("~/alpha")
	r.press("Choose folder…")
	r.until("the header names the folder", func() bool { return r.shows("~/Desktop") })
	r.press("~/Desktop")
	r.press("New Workspace…")
	if !r.shows("~/Desktop") {
		t.Errorf("the draft does not hold the folder of the conversation: %q", r.tt.Texts())
	}
	r.tt.Type("Site")
	r.press("Create")
	site := "/Users/sam/.config/gotato/workspaces/site"
	r.pump("the conversation moves", func() bool { return len(r.daemon.moves.list()) == 2 })
	want := []contract.SetSessionWorkspace{{Workspace: "/Users/sam/Desktop"}, {Workspace: site}}
	if got := r.daemon.moves.list(); !slices.Equal(got, want) {
		t.Errorf("the Daemon was asked for %+v, want %+v", got, want)
	}
}

// A folder picked while the first message has its conversation made is the place
// of that conversation, which is the one the person sees, also when the system's
// dialog tells of it only later.
func TestAFolderPickedWhileAConversationIsMade(t *testing.T) {
	pick := func(r *rig) func(dir string) { return r.app.spaces.workLater() }
	for name, act := range map[string]func(r *rig){
		"before it is made": func(r *rig) {
			pick(r)("/work/beta")
			r.made()
		},
		"after it is made": func(r *rig) {
			choose := pick(r)
			r.made()
			choose("/work/beta")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := slowRig(t)
			r.say("first", 0)
			act(r)
			r.pump("the Daemon is asked", func() bool { return len(r.daemon.moves.list()) == 1 })
			if got := r.daemon.moves.list()[0].Workspace; got != "/work/beta" {
				t.Errorf("the conversation works in %q", got)
			}
		})
	}
}
