package window

import (
	"slices"
	"strconv"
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
		{searchFilter{sort: sortRecent, placed: true}, []string{"c"}},
		{searchFilter{sort: sortMatches, within: monthDays, placed: true, place: "/tax"}, []string{"b", "a"}},
	}
	for _, c := range cases {
		if got := idsOf(c.filter.apply(found, filterNow)); !slices.Equal(got, c.want) {
			t.Errorf("%+v keeps %q, want %q", c.filter, got, c.want)
		}
	}
	if got := idsOf(found); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Errorf("the filter changed what was found: %q", got)
	}
	places := placesOf(found)
	if want := []foundPlace{{"/tax", 3}, {"", 1}}; !slices.Equal(places, want) {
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

// The menu of Where offers a place for each letter, and always the one chosen,
// though none or few of the conversations found work in it.
func TestThePlaceChosenIsAlwaysOffered(t *testing.T) {
	var places []foundPlace
	for i := range placesOffered + 5 {
		places = append(places, foundPlace{dir: "/" + strconv.Itoa(i), count: 100 - i})
	}
	for name, c := range map[string]struct {
		filter searchFilter
		last   foundPlace
	}{
		"none":        {searchFilter{}, places[placesOffered-1]},
		"one shown":   {searchFilter{placed: true, place: "/3"}, places[placesOffered-1]},
		"one of few":  {searchFilter{placed: true, place: places[placesOffered+2].dir}, places[placesOffered+2]},
		"one of none": {searchFilter{placed: true, place: "/gone"}, foundPlace{dir: "/gone"}},
	} {
		got := c.filter.offered(places)
		if len(got) != placesOffered || got[len(got)-1] != c.last {
			t.Errorf("with %s chosen %d places are offered and %+v is last, want %+v", name, len(got), got[len(got)-1], c.last)
		}
	}
	if got := (searchFilter{placed: true, place: "/gone"}).offered(nil); !slices.Equal(got, []foundPlace{{dir: "/gone"}}) {
		t.Errorf("with nothing found %+v is offered", got)
	}
}

// A conversation whose creation the Daemon did not state counts by its last change,
// as it does in the sidebar.
func TestSortingByCreationWithoutOne(t *testing.T) {
	old := foundAt("old", "", 1, 9, 9)
	unstated := foundAt("unstated", "", 1, 2, 2)
	unstated.Session.CreatedAt = time.Time{}
	if got := idsOf(searchFilter{sort: sortCreated}.apply([]contract.SessionFound{old, unstated}, filterNow)); !slices.Equal(got, []string{"unstated", "old"}) {
		t.Errorf("the order is %q", got)
	}
}
