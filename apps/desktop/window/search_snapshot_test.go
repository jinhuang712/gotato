package window

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// snapFound is what a search for "refund" finds in the conversations of the
// design sheet: one by its title and its text, two by their text, and one by
// its title alone.
func snapFound(a *App) []contract.SessionFound {
	byID := map[string]contract.SessionInfo{}
	for _, s := range a.convs.sessions.Peek() {
		byID[s.ID] = s
	}
	return []contract.SessionFound{
		{Session: byID["t1"], Count: 3, Matches: []contract.Match{
			{Item: "u1", By: contract.SaidByPerson, Text: "The refund of 12 March is not in the bank statement yet, so March is short by one line."},
			{Item: "r1", By: contract.SaidByAgent, Text: "Once the refund comes in, the statement and the receipts agree."},
		}},
		{Session: byID["t2"], Count: 2, Matches: []contract.Match{
			{Item: "u1", By: contract.SaidByPerson, Text: "Which form do I need for the refund of the flight?"},
			{Item: "r1", By: contract.SaidByAgent, Text: "The airline says the refund takes 7 to 10 working days."},
		}},
		{Session: byID["t3"], Count: 1, Matches: []contract.Match{
			{Item: "r2", By: contract.SaidByAgent, Text: "One refund of €128 came on 12 May, so May matches now."},
		}},
		{Session: contract.SessionInfo{ID: "a9", Title: "Refund for the concert"}},
	}
}

// searchSnapApp is the App of the design sheet with the search view open on
// text, and what it found.
func searchSnapApp(text string, found func(*App) []contract.SessionFound) *App {
	a := spaceSnapApp(Prefs{Folded: []string{"/Users/sam/.config/gotato/workspaces/passport"}})
	a.convs.sessions.Update(func(list []contract.SessionInfo) []contract.SessionInfo {
		return append(slices.Clone(list), contract.SessionInfo{ID: "a9", Title: "Refund for the concert", UpdatedAt: fixedNow.Add(-9 * day)})
	})
	a.search.shown.Set(true)
	a.search.text.Set(text)
	if found != nil {
		a.search.found.Set(searchFound{text: text, sessions: found(a)})
	}
	return a
}

// The search view: before a search, with what it found, with nothing found,
// with the menu of Where open, and with a filter set.
func TestSnapshotSearch(t *testing.T) {
	size := image.Pt(spaceSnapWidth, spaceSnapHeight)
	snapSpaceView(t, "search", size, searchSnapApp("refund", snapFound), nothing)
	snapSpaceView(t, "search-empty", size, searchSnapApp("", nil), nothing)
	snapSpaceView(t, "search-none", size, searchSnapApp("invoice", func(*App) []contract.SessionFound { return nil }), nothing)
	snapSpaceView(t, "search-hover", size, searchSnapApp("refund", snapFound), func(tt *ui.Tester) {
		if err := tt.Hover("Once the refund comes in, the statement and the receipts agree."); err != nil {
			t.Fatal(err)
		}
	})
	snapSpaceView(t, "search-where", size, searchSnapApp("refund", snapFound), func(tt *ui.Tester) {
		if err := tt.Click("Where"); err != nil {
			t.Fatal(err)
		}
	})
	filtered := searchSnapApp("refund", snapFound)
	filtered.search.filter.Set(searchFilter{sort: sortMatches, within: weekDays})
	snapSpaceView(t, "search-filtered", size, filtered, nothing)
}
