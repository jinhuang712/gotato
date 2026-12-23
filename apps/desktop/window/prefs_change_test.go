package window

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Two windows on one file, as those of two builds are, each keep what the
// person did in the other.
func TestTwoWindowsKeepWhatWasDoneInTheOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	at := fixedNow.Add(-time.Hour)
	first := newPreferences(path)
	first.change(func(p *Prefs) {
		*p = Prefs{
			Folded: []string{"/old", "/both"}, Days: map[string]bool{"today": true}, SizesPutAway: []string{"p/a"},
			Pinned: map[string]time.Time{"s1": at}, Seen: map[string]time.Time{"s1": at}, SideOrder: []string{"/a", "/b"},
		}
	})
	second := newPreferences(path)

	first.change(func(p *Prefs) {
		unfoldFolder(p, "/old")
		foldFolder(p, "/new")
		put(&p.Pinned, "s2", at)
		p.PinnedFolded, p.SideOrder, p.SeenSince = true, []string{"/b", "/a"}, at
		put(&p.RulesLeft, "taxes", contract.ChangeRules{Text: "Mine."})
	})
	second.change(func(p *Prefs) {
		foldFolder(p, "/other")
		delete(p.Pinned, "s1")
		put(&p.Days, "week", false)
		p.SizesPutAway = append(p.SizesPutAway, "p/b")
		delete(p.Seen, "s1")
		put(&p.Seen, "s2", at)
	})

	got := loadPrefs(path)
	if want := []string{"/both", "/new", "/other"}; !slices.Equal(got.Folded, want) {
		t.Errorf("folded %q, want %q", got.Folded, want)
	}
	if !got.PinnedFolded || !slices.Equal(got.SideOrder, []string{"/b", "/a"}) || !got.SeenSince.Equal(at) || got.RulesLeft["taxes"].Text != "Mine." {
		t.Errorf("the second window took back what the first did: %+v", got)
	}
	if _, kept := got.Pinned["s1"]; kept || len(got.Pinned) != 1 {
		t.Errorf("pinned %v, want what the first pinned without what the second let go", got.Pinned)
	}
	if _, kept := got.Seen["s1"]; kept || len(got.Seen) != 1 || len(got.Days) != 2 || len(got.SizesPutAway) != 2 {
		t.Errorf("seen %v, days %v, sizes %v", got.Seen, got.Days, got.SizesPutAway)
	}
}

// What a view read of the Prefs stays as it was while they change, and no change
// of one window's Prefs reaches those of another.
func TestAChangeLeavesWhatWasReadAlone(t *testing.T) {
	ps := newPreferences("")
	ps.change(func(p *Prefs) {
		foldFolder(p, "/a")
		put(&p.Days, "today", true)
		putCard(p, CardPref{cardContext, placeComposer, cardSmall})
	})
	before := ps.Peek()
	ps.change(func(p *Prefs) {
		unfoldFolder(p, "/a")
		foldFolder(p, "/b")
		p.Days["today"] = false
		putCard(p, CardPref{cardContext, placeSidebar, cardLarge})
	})
	if !slices.Equal(before.Folded, []string{"/a"}) || !before.Days["today"] || before.card(cardContext).Place != placeComposer {
		t.Errorf("the Prefs read before the change became %+v", before)
	}
}
