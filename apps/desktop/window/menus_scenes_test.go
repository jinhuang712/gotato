package window

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
)

// menuScene is one menu of the window and the way to open it: open gives the
// tester with the menu showing, and entries are the entries of the menu that
// the window shows with it, each as its label, a space and its letter.
type menuScene struct {
	name    string
	open    func(t *testing.T) *ui.Tester
	entries []string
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

// menuScenes are the menus of the window, each in the state that shows the
// most of it: every entry that it can have, and none left out.
func menuScenes() []menuScene {
	return []menuScene{
		{"more", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := sampledRig(t)
			if err := r.tt.Click("More"); err != nil {
				t.Fatal(err)
			}
			settle(r.tt)
			return r.tt
		}, []string{"Rename R", "Fork F", "Copy as Markdown M", "Copy Session ID I", "Export as Markdown… E", "Open Context O", "Compact now C", "Delete D"}},
		{"more-running", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := newRig(t)
			r.app.cfg.SaveFile = func(string, []byte) {}
			r.running()
			if err := r.tt.Click("More"); err != nil {
				t.Fatal(err)
			}
			settle(r.tt)
			return r.tt
		}, []string{"Rename R", "Fork F", "Copy as Markdown M", "Copy Session ID I", "Export as Markdown… E", "Open Context O", "Compact now C", "Delete D"}},
		{"conversation-running", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := newRig(t)
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", Running: true}})
			r.tt.Frame()
			return rightClicked(t, r.tt, "A task")
		}, []string{"Rename R", "Pin P", "Fork F", "Copy Session ID I", "Delete D"}},
		{"conversation", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := newRig(t)
			r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
			r.tt.Frame()
			return rightClicked(t, r.tt, "A task")
		}, []string{"Rename R", "Pin P", "Fork F", "Copy Session ID I", "Delete D"}},
		{"folder", func(t *testing.T) *ui.Tester {
			t.Helper()
			r, _ := sideRig(t)
			r.app.opener.reveal = func(string) {}
			return rightClicked(t, r.tt, "alpha")
		}, []string{"New conversation here N", "Copy path C", "Reveal in Finder F"}},
		{"workspace", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, spaceSide(t).tt, "Taxes")
		}, []string{"New conversation here N", "Open O", "Rename R", "Delete D"}},
		{"person", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, sampledRig(t).tt, "Split chat.go so the window only draws. Keep the tests green.")
		}, []string{"Copy C", "Edit E", "Rewind to here R", "Fork from here F"}},
		{"queued", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, newQueue(t, core.MessageSourceSteer).tt, "text of q1")
		}, []string{"Edit E", "Remove R"}},
		{"reply", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := newRig(t)
			r.openPriced()
			return rightClicked(t, r.tt, sampleReplyText)
		}, []string{"Copy C", "Copy as Markdown M", "Quote in the composer Q", "Open usage O"}},
		{"compaction", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := newRig(t)
			merge := r.openMergedRecap()
			return rightClicked(t, r.tt, compactionText(merge.Compaction))
		}, []string{"Open in Context O", "Copy recap C"}},
		{"tool", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := sampledRig(t)
			if err := r.tt.Click("Worked"); err != nil {
				t.Fatal(err)
			}
			r.tt.Advance(snapSettle)
			return rightClicked(t, r.tt, sampleCommand)
		}, []string{"Expand E", "Copy command C", "Copy input I", "Copy output U"}},
		{"progress", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, sampledRig(t).tt, "Progress card")
		}, []string{"Copy checklist C", "Small S", "Large L", "Move to the sidebar V"}},
		{"card", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, newCardRig(t).tt, "Context card")
		}, []string{"Small S", "Medium M", "Large L", "Move over the composer V"}},
		{"file", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, usedRig(t, cardFiles).tt, "costs.csv, spreadsheets")
		}, []string{"Copy path C", "Reveal in Finder F", "Small S", "Medium M", "Large L", "Move over the composer V"}},
		{"task", func(t *testing.T) *ui.Tester {
			t.Helper()
			r := tasksRig(t, workTasks...)
			return rightClicked(t, r.tt, "npm run dev, running")
		}, []string{"Open log O", "Copy command C", "Stop T", "Small S", "Medium M", "Large L", "Move over the composer V"}},
		{"source", func(t *testing.T) *ui.Tester {
			t.Helper()
			return rightClicked(t, usedRig(t, cardSources).tt, "Invoice rules, web pages")
		}, []string{"Open in browser O", "Copy address C", "Small S", "Medium M", "Large L", "Move over the composer V"}},
		{"model", func(t *testing.T) *ui.Tester {
			t.Helper()
			r, _ := newModelsRig(t)
			return rightClicked(t, r.tt, "Haiku 5.5")
		}, []string{"Make default M"}},
	}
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
