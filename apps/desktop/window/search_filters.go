package window

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sortMatches sorts what the search found by how many times each
// conversation holds the text; it also sorts by sortRecent and sortCreated,
// as the sidebar does.
const sortMatches = "matches"

// searchFilter is how the search view sorts and filters the conversations
// found: by what, updated within how many days (0 for any time), and, once
// placed, in which folder or Workspace alone ("" for no folder). Who said the
// text is the Daemon's to filter, as it lists only the first matches.
type searchFilter struct {
	sort   string
	within int
	placed bool
	place  string
}

// newSearchFilter returns the filter that hides nothing and sorts by the last
// update.
func newSearchFilter() searchFilter { return searchFilter{sort: sortRecent} }

// timely says the conversation was updated within the filter's days.
func (f searchFilter) timely(info contract.SessionInfo, now time.Time) bool {
	return f.within == 0 || daysAgo(info.UpdatedAt, now) <= f.within
}

// apply is what of found the filter keeps, in its order.
func (f searchFilter) apply(found []contract.SessionFound, now time.Time) []contract.SessionFound {
	kept := slices.DeleteFunc(slices.Clone(found), func(x contract.SessionFound) bool {
		return !f.timely(x.Session, now) || f.placed && x.Session.Workspace != f.place
	})
	slices.SortStableFunc(kept, func(x, y contract.SessionFound) int {
		switch f.sort {
		case sortMatches:
			return cmp.Or(cmp.Compare(y.Count, x.Count), y.Session.UpdatedAt.Compare(x.Session.UpdatedAt))
		case sortCreated:
			return y.Session.CreatedAt.Compare(x.Session.CreatedAt)
		}
		return y.Session.UpdatedAt.Compare(x.Session.UpdatedAt)
	})
	return kept
}

// foundPlace is a folder or a Workspace that conversations found work in,
// and how many of them do.
type foundPlace struct {
	dir   string
	count int
}

// placesOf lists the folders and Workspaces the conversations of found work
// in, those with the most first, then by their folder.
func placesOf(found []contract.SessionFound) []foundPlace {
	counts := map[string]int{}
	for _, x := range found {
		counts[x.Session.Workspace]++
	}
	places := make([]foundPlace, 0, len(counts))
	for dir, n := range counts {
		places = append(places, foundPlace{dir: dir, count: n})
	}
	slices.SortFunc(places, func(x, y foundPlace) int { return cmp.Or(cmp.Compare(y.count, x.count), strings.Compare(x.dir, y.dir)) })
	return places
}

// freeLetter is the key of the first letter of name that no other entry of a
// menu has, or of the first letter of the alphabet that none has, and false
// when all are taken.
func freeLetter(name string, used map[ui.Key]bool) (ui.Key, bool) {
	for _, r := range strings.ToUpper(name) + "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		if r < 'A' || r > 'Z' {
			continue
		}
		if k := ui.KeyA + ui.Key(r-'A'); !used[k] {
			used[k] = true
			return k, true
		}
	}
	return 0, false
}

// searchPills builds the row of buttons under the field. Each opens the menu
// of one way to sort or filter what was found, and says what it is set to; one
// set otherwise than at first is filled.
func (a *App) searchPills() {
	f := func() searchFilter { return a.search.filter.Get() }
	ui.Row().Style(s.Gap(gapTight), s.Padding(gapTight, 0, 0, 0)).Children(func() {
		a.searchPill(searchPill{key: "sort", name: "Sort by", icon: iconSort, fill: a.sortItems,
			label: func() string { return sortNames[f().sort] }, set: func() bool { return f().sort != sortRecent }})
		a.searchPill(searchPill{key: "time", name: "Updated", icon: clockIcon, fill: a.withinItems,
			label: func() string { return withinNames[f().within] }, set: func() bool { return f().within != 0 }})
		a.searchPill(searchPill{key: "by", name: "Said by", icon: iconYou, fill: a.byItems,
			label: func() string { return byNames[a.search.by.Get()] }, set: func() bool { return a.search.by.Get() != "" }})
		a.searchPill(searchPill{key: "place", name: "Where", icon: iconFolder, fill: a.placeItems,
			label: func() string {
				if f().placed {
					return a.placeNameOf(f().place)
				}
				return "All places"
			}, set: func() bool { return f().placed }})
	})
}

// searchPill is one button of the row under the search field: its key, the
// name a screen reader reads, its icon, what its label says, whether it is set
// otherwise than at first, and what fills its menu.
type searchPill struct {
	key, name string
	icon      *ui.SVG
	label     func() string
	set       func() bool
	fill      func(m *letterMenu)
}

// The sizes of a button of the row, in points: the room before its icon,
// which is a little less than after its label, so that the icon looks
// centered in it, and the size of its chevron.
const (
	pillLead    = padControl - 2
	pillChevron = iconSize - 4
)

// The names of the choices of each button, as its menu and its label say them.
var (
	sortNames   = map[string]string{sortRecent: "Recent", sortMatches: "Most matches", sortCreated: "Created"}
	withinNames = map[int]string{0: "Any time", weekDays: "Past week", monthDays: "Past month"}
	byNames     = map[string]string{"": "Anyone", contract.SaidByPerson: "You", contract.SaidByAgent: "Agent"}
)

// pillSet is a button whose choice is not the first: filled, in the text's
// color.
var pillSet = s.Of(s.Background(colors.fill2), s.TextColor(colors.text), s.BorderColor(s.Transparent))

// searchPill builds one button of the row: its icon, its label and a
// chevron, named for a screen reader as what it sets.
func (a *App) searchPill(p searchPill) {
	open := ui.NewSignal(false)
	a.buttonMenu(open, ui.Placement{Align: s.Start, Offset: menuPlaceGap}, p.fill).Key("search-"+p.key).Label(p.name).
		Style(s.Height(controlHeight), s.Padding(0, padControl, 0, pillLead), s.Gap(gapTight), s.Radius(radiusControl), s.FontSize(sizeUI),
			s.TextColor(a.look.text2), s.BorderWidth(1), s.BorderColor(a.look.line2), ground, s.When(p.set, pillSet)).
		Children(func() {
			ui.Icon(p.icon).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
			ui.Text(p.label).Style(s.SingleLine(true))
			ui.Icon(iconDown).Style(s.Width(pillChevron), s.Height(pillChevron), s.TextColor(a.look.muted), s.NoShrink(true))
		})
}

// setFilter changes the filter of the view.
func (a *App) setFilter(change func(f *searchFilter)) {
	f := a.search.filter.Peek()
	change(&f)
	a.search.filter.Set(f)
}

// sortItems are the entries of the menu of Sort by.
func (a *App) sortItems(m *letterMenu) {
	now := a.search.filter.Peek().sort
	for _, c := range []struct {
		value string
		key   ui.Key
	}{{sortRecent, ui.KeyR}, {sortMatches, ui.KeyM}, {sortCreated, ui.KeyC}} {
		m.Item(sortNames[c.value], c.key).Radio(now == c.value).OnClick(func() { a.setFilter(func(f *searchFilter) { f.sort = c.value }) })
	}
}

// withinItems are the entries of the menu of Updated.
func (a *App) withinItems(m *letterMenu) {
	now := a.search.filter.Peek().within
	for _, c := range []struct {
		days int
		key  ui.Key
	}{{0, ui.KeyA}, {weekDays, ui.KeyW}, {monthDays, ui.KeyM}} {
		m.Item(withinNames[c.days], c.key).Radio(now == c.days).OnClick(func() { a.setFilter(func(f *searchFilter) { f.within = c.days }) })
	}
}

// byItems are the entries of the menu of Said by, each of which asks the
// Daemon again.
func (a *App) byItems(m *letterMenu) {
	now := a.search.by.Peek()
	for _, c := range []struct {
		by  string
		key ui.Key
	}{{"", ui.KeyN}, {contract.SaidByPerson, ui.KeyY}, {contract.SaidByAgent, ui.KeyA}} {
		m.Item(byNames[c.by], c.key).Radio(now == c.by).OnClick(func() {
			a.search.by.Set(c.by)
			a.runSearch()
		})
	}
}

// placeItems are the entries of the menu of Where: All places, then each
// folder and Workspace that conversations found in the time chosen work in,
// with how many. The place chosen stays an entry when none of them is in it.
func (a *App) placeItems(m *letterMenu) {
	f := a.search.filter.Peek()
	used := map[ui.Key]bool{ui.KeyA: true}
	m.Item("All places", ui.KeyA).Radio(!f.placed).OnClick(func() { a.setFilter(func(f *searchFilter) { f.placed, f.place = false, "" }) })
	listed := slices.DeleteFunc(a.foundListed(), func(x contract.SessionFound) bool { return !f.timely(x.Session, a.cfg.Now()) })
	places := placesOf(listed)
	if f.placed && !slices.ContainsFunc(places, func(p foundPlace) bool { return p.dir == f.place }) {
		places = append(places, foundPlace{dir: f.place})
	}
	for _, p := range places {
		name := a.placeNameOf(p.dir)
		key, ok := freeLetter(name, used)
		if !ok {
			// [LIMITATION] a menu holds 26 entries, one to a letter: the places with the fewest conversations found are left out.
			break
		}
		m.Item(name, key).Radio(f.placed && f.place == p.dir).Note(strconv.Itoa(p.count)).OnClick(func() { a.setFilter(func(f *searchFilter) { f.placed, f.place = true, p.dir }) })
	}
}

// placeNameOf is the name of the named Workspace whose folder is dir, or of
// the folder, or noFolder for none.
func (a *App) placeNameOf(dir string) string {
	if w, ok := a.spaceByDir(dir); ok {
		return w.Name
	}
	return folderBase(dir, a.cfg.Home)
}
