package window

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// menuScene is one menu of the window and the way to open it, in the state that
// shows the most of the menu.
type menuScene struct {
	name string
	// window builds the window. Its menu opens by a right click on what is
	// labeled at, or on the first text that begins so, or by a click on the
	// button of that label.
	window     func(t *testing.T) *ui.Tester
	at, button string
	// entries are what the menu holds, each as its label, a space and its letter.
	entries []string
}

// open gives the tester of the scene with the menu showing.
func (m menuScene) open(t *testing.T) *ui.Tester {
	t.Helper()
	tt := m.window(t)
	if m.at != "" {
		return rightClicked(t, tt, wholeText(tt, m.at))
	}
	if err := tt.Click(m.button); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	settle(tt)
	return tt
}

// wholeText is begin when something of the window has that label, and the first
// text that begins with it otherwise.
func wholeText(tt *ui.Tester, begin string) string {
	if _, ok := tt.Find(begin); ok {
		return begin
	}
	for _, text := range tt.Texts() {
		if strings.HasPrefix(text, begin) {
			return text
		}
	}
	return begin
}

// rightClicked opens the menu of the text at on the rig's tester.
func rightClicked(t *testing.T, tt *ui.Tester, at string) *ui.Tester {
	t.Helper()
	if err := tt.RightClick(at); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	settle(tt)
	return tt
}

// sampledRig is a rig showing the sample conversation, with the window able
// to show a file and to save one.
func sampledRig(t *testing.T) *rig {
	t.Helper()
	r := newRigListing(t, sampleList)
	r.app.cfg.SaveFile = func(string, []byte) {}
	r.app.opener.reveal = func(string) {}
	r.sampled()
	return r
}

// The entries that more than one menu holds.
var (
	moreEntries         = []string{"Rename R", "Fork F", "Copy as Markdown M", "Copy Session ID I", "Export as Markdown… E", "Open Context O", "Compact now C", "Delete D"}
	conversationEntries = []string{"Rename R", "Pin P", "Fork F", "Copy Session ID I", "Delete D"}
	// cardEntries are those of a card that stands large in the sidebar.
	cardEntries = []string{"Small S", "Medium M", "Large L", "Show as composer card V"}
)

// menuScenes are the menus of the window, with every entry that each can have.
func menuScenes() []menuScene {
	return []menuScene{
		{name: "more", window: sampledWindow, button: "More", entries: moreEntries},
		{name: "more-running", window: runningWindow, button: "More", entries: moreEntries},
		{name: "conversation", window: listOf(contract.SessionInfo{ID: "s1", Title: "A task"}), at: "A task", entries: conversationEntries},
		{name: "conversation-running", window: listOf(contract.SessionInfo{ID: "s1", Title: "A task", Running: true}), at: "A task", entries: conversationEntries},
		{name: "folder", window: foldersWindow, at: "alpha", entries: []string{"New conversation here N", "Copy path C", "Reveal in Finder F"}},
		{name: "workspace", window: spaceWindow, at: "Taxes",
			entries: []string{"New conversation here N", "Open O", "Rename R", "Delete D"}},

		{name: "person", window: sampledWindow, at: "Split chat.go so the window only draws. Keep the tests green.",
			entries: []string{"Copy C", "Edit E", "Rewind to here R", "Fork from here F"}},
		{name: "queued", window: queueWindow, at: "text of q1",
			entries: []string{"Edit E", "Remove R"}},
		{name: "reply", window: pricedWindow, at: sampleReplyText,
			entries: []string{"Copy C", "Copy as Markdown M", "Quote in the composer Q", "Open usage O"}},
		{name: "compaction", window: compactedWindow, at: "Context compacted", entries: []string{"Open in Context O", "Copy recap C"}},
		{name: "tool", window: unfoldedWindow, at: sampleCommand,
			entries: []string{"Expand E", "Copy command C", "Copy input I", "Copy output U"}},

		{name: "progress", window: sampledWindow, at: "Progress card",
			entries: []string{"Copy checklist C", "Composer tag S", "Composer card L", "Show as panel card V"}},
		{name: "card", window: cardWindow, at: "Context card", entries: cardEntries},
		{name: "file", window: filesWindow, at: "costs.csv, spreadsheets",
			entries: slices.Concat([]string{"Copy path C", "Reveal in Finder F"}, cardEntries)},
		{name: "task", window: tasksWindow, at: "npm run dev, running",
			entries: slices.Concat([]string{"Open log O", "Copy command C", "Stop T"}, cardEntries)},
		{name: "source", window: sourcesWindow, at: "Invoice rules, web pages",
			entries: slices.Concat([]string{"Open in browser O", "Copy address C"}, cardEntries)},
		{name: "model", window: modelsWindow, at: "Haiku 5.5", entries: []string{"Make default M"}},
	}
}

func sampledWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return sampledRig(t).tt
}

func spaceWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return spaceSide(t).tt
}

func queueWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return newQueue(t, core.MessageSourceSteer).tt
}

func cardWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return newCardRig(t).tt
}

func filesWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return usedRig(t, cardFiles).tt
}

func tasksWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return tasksRig(t, workTasks...).tt
}

func sourcesWindow(t *testing.T) *ui.Tester {
	t.Helper()
	return usedRig(t, cardSources).tt
}

// runningWindow is a conversation whose Run goes, in a window that can save a
// file.
func runningWindow(t *testing.T) *ui.Tester {
	t.Helper()
	r := newRig(t)
	r.app.cfg.SaveFile = func(string, []byte) {}
	r.running()
	return r.tt
}

// listOf is a window whose sidebar lists one conversation.
func listOf(one contract.SessionInfo) func(t *testing.T) *ui.Tester {
	return func(t *testing.T) *ui.Tester {
		t.Helper()
		r := newRig(t)
		r.app.convs.sessions.hear([]contract.SessionInfo{one})
		r.tt.Frame()
		return r.tt
	}
}

// foldersWindow lists the conversations by their folders, which the window can
// show.
func foldersWindow(t *testing.T) *ui.Tester {
	t.Helper()
	r, _ := sideRig(t)
	r.app.opener.reveal = func(string) {}
	return r.tt
}

func pricedWindow(t *testing.T) *ui.Tester {
	t.Helper()
	r := newRig(t)
	r.openPriced()
	return r.tt
}

func compactedWindow(t *testing.T) *ui.Tester {
	t.Helper()
	r := newRig(t)
	r.openCompacted()
	return r.tt
}

// unfoldedWindow is the sample conversation with its work unfolded.
func unfoldedWindow(t *testing.T) *ui.Tester {
	t.Helper()
	r := sampledRig(t)
	if err := r.tt.Click("Worked"); err != nil {
		t.Fatal(err)
	}
	r.tt.Advance(snapSettle)
	return r.tt
}

func modelsWindow(t *testing.T) *ui.Tester {
	t.Helper()
	r, _ := newModelsRig(t)
	return r.tt
}

// split takes an entry of a scene apart: its label, and its letter.
func split(entry string) (label, letter string) {
	at := strings.LastIndex(entry, " ")
	return entry[:at], entry[at+1:]
}

// labels are the labels of the entries of a scene.
func (m menuScene) labels() []string {
	var out []string
	for _, e := range m.entries {
		label, _ := split(e)
		out = append(out, label)
	}
	return out
}
