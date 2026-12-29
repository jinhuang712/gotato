package window

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
			return createdOf(y.Session).Compare(createdOf(x.Session))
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

// placesOffered is how many places the menu of Where offers: one to a letter, less
// the one of All places.
const placesOffered = int('Z' - 'A')

// offered are the places the menu of Where offers among those found: those with
// the most conversations, and the one chosen in any case, so that the menu shows
// what the filter is set to.
func (f searchFilter) offered(places []foundPlace) []foundPlace {
	// [LIMITATION] an entry of a menu has a letter of its own: the places with the fewest conversations found are left out.
	shown := places[:min(len(places), placesOffered)]
	chosen := func(p foundPlace) bool { return p.dir == f.place }
	if !f.placed || slices.ContainsFunc(shown, chosen) {
		return shown
	}
	last := foundPlace{dir: f.place}
	if i := slices.IndexFunc(places, chosen); i >= 0 {
		last = places[i]
	}
	return append(slices.Clone(shown[:min(len(shown), placesOffered-1)]), last)
}

// freeLetter takes for name the key of its first letter that no other entry of a
// menu has, or of the first letter of the alphabet that none has, and marks it as
// used. It is false when all are taken.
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

// pills builds the row of buttons under the field. Each opens the menu
// of one way to sort or filter what was found, and says what it is set to; one
// set otherwise than at first is filled. The buttons that one line has no room
// for stand on the next.
func (s *searching) pills() {
	f := func() searchFilter { return s.filter.Get() }
	ui.Row().Style(style.Wrap(true), style.Gap(gapTight), style.Padding(gapTight, 0, 0, 0)).Children(func() {
		s.pill(searchPill{key: "sort", name: "Sort by", icon: iconSort, fill: s.sortItems,
			label: func() string { return sortNames[f().sort] }, set: func() bool { return f().sort != sortRecent }})
		s.pill(searchPill{key: "time", name: "Updated", icon: iconClock, fill: s.withinItems,
			label: func() string { return withinNames[f().within] }, set: func() bool { return f().within != 0 }})
		s.pill(searchPill{key: "by", name: "Said by", icon: iconYou, fill: s.byItems,
			label: func() string { return byNames[s.by.Get()] }, set: func() bool { return s.by.Get() != "" }})
		s.pill(searchPill{key: "place", name: "Where", icon: iconFolder, fill: s.placeItems,
			label: func() string {
				if f().placed {
					return s.a.spaces.places().name(f().place)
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
// centered in it, the size of its chevron, and how narrow a long label gets
// before the button moves to the next line. That leaves the four buttons on
// one line of the full column, whatever they are set to.
const (
	pillLead    = padControl - 2
	pillChevron = iconSize - 4
	pillLeast   = 200
)

// pillWidth makes a button as wide as what it holds. One wider than pillLeast
// gives way to the others of its line down to that, and cuts its label.
var pillWidth = style.Of(style.Basis(pillLeast), style.Grow(1), style.MinWidth(0), style.MaxWidth(style.MaxContent))

// The names of the choices of each button, as its menu and its label say them.
var (
	sortNames   = map[string]string{sortRecent: "Recent", sortMatches: "Most matches", sortCreated: "Created"}
	withinNames = map[int]string{0: "Any time", weekDays: "Past week", monthDays: "Past month"}
	byNames     = map[string]string{"": "Anyone", contract.SaidByPerson: "You", contract.SaidByAgent: "Agent"}
)

// pillSet is a button whose choice is not the first: filled, in the text's
// color.
var pillSet = style.Of(style.Background(colors.fill2), style.TextColor(colors.text), style.BorderColor(style.Transparent))

// pill builds one button of the row: its icon, its label and a
// chevron, named for a screen reader as what it sets.
func (s *searching) pill(p searchPill) {
	open := ui.NewSignal(false)
	s.a.popups.buttonMenu(open, ui.Placement{Align: style.Start, Offset: menuPlaceGap}, p.fill).Key("search-"+p.key).Label(p.name).
		Style(style.Height(controlHeight), style.Padding(0, padControl, 0, pillLead), style.Gap(gapTight), style.Radius(radiusControl), style.FontSize(sizeUI),
			style.TextColor(colors.text2), style.BorderWidth(1), style.BorderColor(colors.line2), pillWidth, ground, style.When(p.set, pillSet)).
		Children(func() {
			ui.Icon(p.icon).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
			ui.Text(p.label).Style(style.SingleLine(true), style.MinWidth(0))
			ui.Icon(iconChevronDown).Style(style.Width(pillChevron), style.Height(pillChevron), style.TextColor(colors.muted), style.NoShrink(true))
		})
}

// setFilter changes the filter of the view.
func (s *searching) setFilter(change func(f *searchFilter)) {
	f := s.filter.Peek()
	change(&f)
	s.filter.Set(f)
}

// sortItems are the entries of the menu of Sort by.
func (s *searching) sortItems(m *letterMenu) {
	now := s.filter.Peek().sort
	for _, c := range []struct {
		value string
		key   ui.Key
	}{{sortRecent, ui.KeyR}, {sortMatches, ui.KeyM}, {sortCreated, ui.KeyC}} {
		m.Item(sortNames[c.value], c.key).Radio(now == c.value).OnClick(func() { s.setFilter(func(f *searchFilter) { f.sort = c.value }) })
	}
}

// withinItems are the entries of the menu of Updated.
func (s *searching) withinItems(m *letterMenu) {
	now := s.filter.Peek().within
	for _, c := range []struct {
		days int
		key  ui.Key
	}{{0, ui.KeyA}, {weekDays, ui.KeyW}, {monthDays, ui.KeyM}} {
		m.Item(withinNames[c.days], c.key).Radio(now == c.days).OnClick(func() { s.setFilter(func(f *searchFilter) { f.within = c.days }) })
	}
}

// byItems are the entries of the menu of Said by, each of which asks the
// Daemon again.
func (s *searching) byItems(m *letterMenu) {
	now := s.by.Peek()
	for _, c := range []struct {
		by  string
		key ui.Key
	}{{"", ui.KeyN}, {contract.SaidByPerson, ui.KeyY}, {contract.SaidByAgent, ui.KeyA}} {
		m.Item(byNames[c.by], c.key).Radio(now == c.by).OnClick(func() {
			s.by.Set(c.by)
			s.run()
		})
	}
}

// placeItems are the entries of the menu of Where: All places, then each
// folder and Workspace that conversations found in the time chosen work in,
// with how many. The place chosen stays an entry when none of them is in it.
func (s *searching) placeItems(m *letterMenu) {
	f := s.filter.Peek()
	used := map[ui.Key]bool{ui.KeyA: true}
	m.Item("All places", ui.KeyA).Radio(!f.placed).OnClick(func() { s.setFilter(func(f *searchFilter) { f.placed, f.place = false, "" }) })
	listed := slices.DeleteFunc(s.foundListed(), func(x contract.SessionFound) bool { return !f.timely(x.Session, s.a.now()) })
	for _, p := range f.offered(placesOf(listed)) {
		name := s.a.spaces.places().name(p.dir)
		key, _ := freeLetter(name, used)
		m.Item(name, key).Radio(f.placed && f.place == p.dir).Note(grouped(p.count)).OnClick(func() { s.setFilter(func(f *searchFilter) { f.placed, f.place = true, p.dir }) })
	}
}
