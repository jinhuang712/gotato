package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// filterNow is the time the filter tests run at.
var filterNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// foundAt is a conversation found count times, in the folder dir, updated
// days before filterNow and made made days before.
func foundAt(id, dir string, count, days, made int) contract.SessionFound {
	return contract.SessionFound{Count: count, Session: contract.SessionInfo{ID: id, Workspace: dir,
		UpdatedAt: filterNow.AddDate(0, 0, -days), CreatedAt: filterNow.AddDate(0, 0, -made)}}
}

// idsOf is the IDs of the conversations of found, in order.
func idsOf(found []contract.SessionFound) []string {
	ids := make([]string, len(found))
	for i, f := range found {
		ids[i] = f.Session.ID
	}
	return ids
}

// The filter keeps the conversations of its time and its place, and sorts
// them by the last update, by how many matches, or by when they were made.
func TestTheFilterOfASearch(t *testing.T) {
	found := []contract.SessionFound{
		foundAt("a", "/tax", 1, 0, 40),
		foundAt("b", "/tax", 5, 3, 3),
		foundAt("c", "", 2, 20, 21),
		foundAt("d", "/tax", 5, 60, 60),
	}
	cases := []struct {
		filter searchFilter
		want   []string
	}{
		{newSearchFilter(), []string{"a", "b", "c", "d"}},
		{searchFilter{sort: sortMatches}, []string{"b", "d", "c", "a"}},
		{searchFilter{sort: sortCreated}, []string{"b", "c", "a", "d"}},
		{searchFilter{sort: sortRecent, within: weekDays}, []string{"a", "b"}},
		{searchFilter{sort: sortRecent, within: monthDays}, []string{"a", "b", "c"}},
		{searchFilter{sort: sortRecent, place: "/home"}, []string{"c"}},
		{searchFilter{sort: sortMatches, within: monthDays, place: "/tax"}, []string{"b", "a"}},
	}
	for _, c := range cases {
		if got := idsOf(c.filter.apply(found, filterNow, "/home")); !slices.Equal(got, c.want) {
			t.Errorf("%+v keeps %q, want %q", c.filter, got, c.want)
		}
	}
	if got := idsOf(found); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Errorf("the filter changed what was found: %q", got)
	}
	places := placesOf(found, "/home")
	if want := []foundPlace{{"/tax", 3}, {"/home", 1}}; !slices.Equal(places, want) {
		t.Errorf("the places are %+v, want %+v", places, want)
	}
}

// Each place in the menu of Where takes the first letter of its name that
// no entry before it took, then any letter free.
func TestTheLettersOfThePlaces(t *testing.T) {
	used := map[ui.Key]bool{ui.KeyA: true}
	var got []ui.Key
	for _, name := range []string{"Taxes", "travel", "Ta", "2026"} {
		k, ok := freeLetter(name, used)
		if !ok {
			t.Fatalf("%q found no letter", name)
		}
		got = append(got, k)
	}
	if want := []ui.Key{ui.KeyT, ui.KeyR, ui.KeyB, ui.KeyC}; !slices.Equal(got, want) {
		t.Errorf("the letters are %v, want %v", got, want)
	}
	for range 22 {
		freeLetter("", used)
	}
	if _, ok := freeLetter("Home", used); ok {
		t.Error("a 27th place found a letter")
	}
}
