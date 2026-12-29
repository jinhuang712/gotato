package window

import (
	"slices"
	"testing"
	"time"
)

// A new list with a filter starts with every group open, whatever is folded in the
// list of all, and each filter keeps folds of its own. Those of the list of all, and
// the file, stay as they are.
func TestEachFilterHasItsOwnFolds(t *testing.T) {
	r, path := sideRig(t)
	r.app.prefs.change(func(p *Prefs) { p.Pinned = map[string]time.Time{"s3": fixedNow} })
	settle(r.tt)
	r.clicks("Fold Pinned")
	r.clicks("beta")
	r.view("Date")
	r.closePanel()
	r.clicks("Fold Today")
	kept := loadPrefs(path)
	all := func(what string) {
		t.Helper()
		if now := loadPrefs(path); !now.PinnedFolded || !now.Days["today"] || len(now.Days) != len(kept.Days) || !slices.Equal(now.Folded, kept.Folded) {
			t.Errorf("%s: the file keeps %v, %v and Pinned folded %v", what, now.Folded, now.Days, now.PinnedFolded)
		}
	}
	r.wantOrder("all by date", "Today", "Older")

	r.view("Last 30 days")
	r.closePanel()
	r.wantOrder("30 days by date", "Apple", "alpha", "Today", "Zebra", "beta", "Fix login", "alpha")
	r.clicks("Fold Today")
	r.clicks("Fold Pinned")
	r.wantOrder("30 days with both folded", "Today")
	r.view("Folder")
	r.closePanel()
	r.wantOrder("30 days by folder", "beta", "Zebra", "alpha", "Fix login")
	r.clicks("alpha")
	r.wantOrder("30 days with alpha folded", "beta", "Zebra", "alpha")
	all("after folds under a filter")

	r.view("Last 7 days")
	r.closePanel()
	r.wantOrder("7 days by folder", "Apple", "alpha", "beta", "Zebra", "alpha", "Fix login")
	r.view("Last 30 days")
	r.closePanel()
	r.wantOrder("30 days again", "beta", "Zebra", "alpha")
	r.app.open("s1")
	settle(r.tt)
	r.wantOrder("30 days with its conversation opened", "beta", "Zebra", "alpha", "Fix login")
	all("after a conversation opened under a filter")

	r.clicks("Clear filter: 30 days")
	r.wantOrder("all by folder again", "beta", "alpha", "Fix login")
	r.view("Date")
	r.closePanel()
	r.wantOrder("all by date again, with the open one in a day folded by hand", "Today", "Older")
	r.view("Last 7 days")
	r.closePanel()
	r.clicks("Clear filter: 7 days")
	r.wantOrder("all by date after another filter", "Today", "Older")
	all("after the filters")
	r.app.open("s2")
	settle(r.tt)
	r.wantOrder("all by date with another opened", "Today", "Zebra", "beta", "Fix login", "alpha", "Older")
}

// A day older than yesterday starts folded, but for one with the open conversation
// or one that runs, for as long as it has it. That leaves nothing in the file, and a
// day the person folds or unfolds stays so.
func TestAnOldDayStartsOpenAroundALiveConversation(t *testing.T) {
	r, path := sideRig(t)
	r.view("Date")
	r.closePanel()
	r.wantOrder("with none open", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older")
	r.app.open("s4")
	settle(r.tt)
	r.wantOrder("with Old news open", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older", "Old news", "beta")
	r.app.open("s1")
	settle(r.tt)
	r.wantOrder("with another open", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older")
	if days := loadPrefs(path).Days; len(days) != 0 {
		t.Errorf("the file keeps the days %v, though the person folded none", days)
	}
	list := sideList()
	list[3].Running = true
	r.app.convs.sessions.hear(list)
	settle(r.tt)
	r.wantOrder("with Old news running", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older", "Old news", "beta")
	r.clicks("Fold Older")
	r.wantOrder("folded by hand", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older")
	if days := loadPrefs(path).Days; !days["older"] {
		t.Errorf("the file keeps the days %v", days)
	}
	r.clicks("Unfold Older")
	r.app.convs.sessions.hear(sideList())
	settle(r.tt)
	r.wantOrder("unfolded by hand, with none live", "Today", "Zebra", "beta", "Fix login", "alpha", "Apple", "alpha", "Older", "Old news", "beta")
}

// A day that is open around a Run stays so under the pointer as the Run ends, until the
// order of the list is let go. One the person folds meanwhile is folded at once.
func TestADayStaysOpenUnderThePointer(t *testing.T) {
	open := []string{"Today", "Fix login", "alpha", "Apple", "alpha", "Last 30 days", "Older", "Old news", "beta"}
	folded := open[:len(open)-2]
	hovered := func() *rig {
		t.Helper()
		r, _ := sideRig(t)
		r.view("Date", "Date created")
		r.closePanel()
		list := sideList()
		list[3].Running = true
		r.app.convs.sessions.hear(list)
		settle(r.tt)
		if err := r.tt.Hover("Old news"); err != nil {
			t.Fatal(err)
		}
		r.app.convs.sessions.hear(sideList())
		r.tt.Frame()
		r.wantOrder("as the Run ends under the pointer", open...)
		return r
	}
	r := hovered()
	r.tt.Advance(holdRest)
	settle(r.tt)
	r.wantOrder("once the pointer rested", folded...)

	r = hovered()
	if err := r.tt.Click("Fold Older"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	r.wantOrder("folded by hand under the pointer", folded...)
}
