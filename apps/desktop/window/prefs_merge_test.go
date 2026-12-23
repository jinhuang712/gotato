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
	first.keep(Prefs{
		Folded: []string{"/old", "/both"}, Days: map[string]bool{"today": true}, SizesPutAway: []string{"p/a"},
		Pinned: map[string]time.Time{"s1": at}, Seen: map[string]time.Time{"s1": at}, SideOrder: []string{"/a", "/b"},
	})
	second := newPreferences(path)

	p := first.Peek()
	p.Folded = []string{"/both", "/new"}
	p.Pinned = map[string]time.Time{"s1": at, "s2": at}
	p.PinnedFolded, p.SideOrder, p.SeenSince = true, []string{"/b", "/a"}, at
	p.RulesLeft = map[string]contract.ChangeRules{"taxes": {Text: "Mine."}}
	first.keep(p)
	q := second.Peek()
	q.Folded = append(slices.Clone(q.Folded), "/other")
	q.Pinned = map[string]time.Time{}
	q.Days = map[string]bool{"today": true, "week": false}
	q.SizesPutAway = []string{"p/a", "p/b"}
	q.Seen = map[string]time.Time{"s2": at}
	second.keep(q)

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
