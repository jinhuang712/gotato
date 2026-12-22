package window

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// choice is one value of a setting of the sidebar's view, and the word the
// panel writes for it.
type choice struct{ value, label string }

// The values of the sidebar's view, in the order the panel offers them.
const (
	groupFolder = "folder"
	groupDate   = "date"
	groupNone   = "none"
	sortRecent  = "recent"
	sortCreated = "created"
	sortName    = "name"
	showAll     = "all"
	showRunning = "running"
	showWeek    = "7days"
	showMonth   = "30days"
)

var (
	groupings = []choice{{groupFolder, "Folder"}, {groupDate, "Date"}, {groupNone, "None"}}
	sortings  = []choice{{sortRecent, "Recent"}, {sortCreated, "Created"}, {sortName, "Name"}}
	showings  = []choice{{showAll, "All"}, {showRunning, "Running"}, {showWeek, "7 days"}, {showMonth, "30 days"}}
)

// known is value when choices offers it, else fallback.
func known(choices []choice, value, fallback string) string {
	if slices.ContainsFunc(choices, func(c choice) bool { return c.value == value }) {
		return value
	}
	return fallback
}

// labelOf is the word the panel writes for value.
func labelOf(choices []choice, value string) string {
	for _, c := range choices {
		if c.value == value {
			return c.label
		}
	}
	return value
}

// itemKind is what one line of the sidebar's list is.
type itemKind int

const (
	// itemRow is a conversation.
	itemRow itemKind = iota
	// itemFolder heads the conversations of one folder, and folds them.
	itemFolder
	// itemWorkspace heads the conversations of one named Workspace, and
	// folds them.
	itemWorkspace
	// itemDay heads the conversations of one day or more, and folds them.
	itemDay
	// itemPinned heads the conversations the person pinned, and folds them.
	itemPinned
	// itemMore is the line that says how many conversations the filter hides.
	itemMore
)

// sideItem is one line of the sidebar's list: a conversation, the header of
// a group, or the line of the hidden ones. Placed rows keep only the
// conversation ID so that the list keeps the rows whose line did not change.
type sideItem struct {
	kind itemKind
	key  string
	// row is the conversation of an itemRow.
	row contract.SessionInfo
	// sub is the name of its folder or Workspace, for a row that does not stand
	// under the header of it, and pinned says the row stands under Pinned.
	sub    string
	pinned bool
	// path is the folder of an itemFolder, name the words of its header or of
	// a day's, and near the name of the folder's parent when another folder
	// has the same name.
	path, name, near string
	// space is the ID of the named Workspace an itemWorkspace heads.
	space string
	// folded says the group of a header is folded, and tally counts the
	// states of its conversations, which its one line then says. day is the
	// ID of an itemDay's group.
	folded bool
	tally  stateTally
	day    string
	// count is the number of the hidden for an itemMore.
	count int
	// grouped says the conversation stands in the group of the folder path.
	grouped bool
	// aloft says the line is drawn on the pointer, with its group.
	aloft bool
	// first says the header is the list's first line, which has less room
	// over it.
	first bool
}

// listing is how the sidebar arranges the conversations: the choices of the
// panel, and what the arrangement needs to know besides.
type listing struct {
	group, sort, show string
	// keep is the open conversation, which the filter never hides.
	keep string
	now  time.Time
	home string
	// folded holds the folders whose group is folded.
	folded map[string]bool
	// order are the folders the person put in an order of their own.
	order []string
	// seen says which results the person looked at.
	seen Prefs
	// spaces are the named Workspaces, whose groups come before the folders'.
	spaces []contract.WorkspaceInfo
	// days says which date groups the person folded or unfolded, by ID; any
	// other is folded when it is older than yesterday.
	days map[string]bool
	// pinned is when the person pinned each conversation of the group at the
	// top, and pinnedFolded whether that group is folded.
	pinned       map[string]time.Time
	pinnedFolded bool
	// hold is the order the list keeps while the pointer moves over it, or
	// nil.
	hold *heldOrder
}

// arrange makes the lines of the sidebar's list of the Sessions: those the
// filter lets through, grouped and ordered as the listing says, and at the
// end the line of how many the filter hid. An empty list has no lines.
func arrange(all []contract.SessionInfo, l listing) []sideItem {
	pins, rest := l.split(all)
	kept, hidden := l.filter(rest)
	slices.SortStableFunc(kept, l.compare)
	items := l.pinnedLines(pins)
	switch l.group {
	case groupFolder:
		items = append(items, l.byFolder(kept)...)
	case groupDate:
		items = append(items, l.byDay(kept)...)
	default:
		items = append(items, l.twoLines(kept)...)
	}
	if len(items) > 0 {
		items[0].first = true
	}
	if hidden > 0 {
		items = append(items, sideItem{kind: itemMore, key: "more", count: hidden})
	}
	return items
}

// filter splits the Sessions into those the listing shows, in a list of its
// own, and the number it hides. The open conversation and a running one are
// shown whatever the filter says.
func (l listing) filter(all []contract.SessionInfo) (kept []contract.SessionInfo, hidden int) {
	for _, s := range all {
		if l.admits(s) {
			kept = append(kept, s)
		} else {
			hidden++
		}
	}
	return kept, hidden
}

// admits reports whether the filter shows s: by the day of its last
// activity, counted as the date headers count it.
func (l listing) admits(s contract.SessionInfo) bool {
	if s.Running || s.ID == l.keep {
		return true
	}
	switch l.show {
	case showRunning:
		return false
	case showWeek:
		return daysAgo(s.UpdatedAt, l.now) <= weekDays
	case showMonth:
		return daysAgo(s.UpdatedAt, l.now) <= monthDays
	}
	return true
}

// at is when a Session last changed, as the list orders by it: the time held
// while the pointer moves over the list, else the Session's own.
func (l listing) at(s contract.SessionInfo) time.Time {
	if l.hold != nil {
		if at, ok := l.hold.clock[s.ID]; ok {
			return at
		}
	}
	return s.UpdatedAt
}

// compare orders two Sessions as the listing sorts them: the most recent
// activity first, the newest first, or by title, and the most recent
// activity first among equals.
func (l listing) compare(a, b contract.SessionInfo) int {
	switch l.sort {
	case sortCreated:
		if c := createdOf(b).Compare(createdOf(a)); c != 0 {
			return c
		}
	case sortName:
		if c := strings.Compare(strings.ToLower(titleOf(a)), strings.ToLower(titleOf(b))); c != 0 {
			return c
		}
	}
	return l.at(b).Compare(l.at(a))
}

// createdOf is when a Session was made, or when it last changed when the
// Daemon did not say.
func createdOf(s contract.SessionInfo) time.Time {
	if s.CreatedAt.IsZero() {
		return s.UpdatedAt
	}
	return s.CreatedAt
}

// folderGroup is the conversations of one folder, with the times its place
// among the groups follows.
type folderGroup struct {
	dir  string
	rows []contract.SessionInfo
	// active is the latest activity in the group, and newest the latest
	// creation.
	active, newest time.Time
}

// byFolder makes one group of the Sessions of each folder. The groups follow
// the sort: the latest activity in them, the newest conversation in them, or
// the folder's name; those the person dragged come before them, in the order
// they were given. The groups of named Workspaces come first, and a Workspace
// with no conversation after them, which the filter hides.
func (l listing) byFolder(list []contract.SessionInfo) []sideItem {
	var named, plain []*folderGroup
	for _, g := range l.collect(list) {
		if _, ok := l.spaceAt(g.dir); ok {
			named = append(named, g)
		} else {
			plain = append(plain, g)
		}
	}
	named = append(named, l.emptySpaces(named)...)
	names := folderNames(plain, l.home)
	for _, g := range named {
		w, _ := l.spaceAt(g.dir)
		names[g.dir] = folderName{name: w.Name}
	}
	l.sortGroups(named, names)
	l.sortGroups(plain, names)
	var items []sideItem
	for _, g := range named {
		items = append(items, l.groupLines(g, itemWorkspace, names[g.dir])...)
	}
	for _, g := range plain {
		items = append(items, l.groupLines(g, itemFolder, names[g.dir])...)
	}
	return items
}

// collect makes the groups of the Sessions by the folder each works in, in
// the order of the first of each.
func (l listing) collect(list []contract.SessionInfo) []*folderGroup {
	var groups []*folderGroup
	at := map[string]*folderGroup{}
	for _, s := range list {
		dir := s.Workspace
		g := at[dir]
		if g == nil {
			g = &folderGroup{dir: dir}
			at[dir] = g
			groups = append(groups, g)
		}
		g.rows = append(g.rows, s)
		g.active = latest(g.active, l.at(s))
		g.newest = latest(g.newest, createdOf(s))
	}
	return groups
}

// sortGroups orders groups: those the person dragged as they were given, and
// the others after them as the sort says, naming each by names, with those of
// no conversation last.
func (l listing) sortGroups(groups []*folderGroup, names map[string]folderName) {
	place := func(g *folderGroup) int {
		if i := slices.Index(l.order, g.dir); i >= 0 {
			return i
		}
		if len(g.rows) == 0 {
			return len(l.order) + 1
		}
		return len(l.order)
	}
	slices.SortStableFunc(groups, func(a, b *folderGroup) int {
		if c := place(a) - place(b); c != 0 {
			return c
		}
		switch l.sort {
		case sortCreated:
			return b.newest.Compare(a.newest)
		case sortName:
			return strings.Compare(strings.ToLower(names[a.dir].name), strings.ToLower(names[b.dir].name))
		}
		return b.active.Compare(a.active)
	})
}

// spaceAt finds the named Workspace whose directory is dir.
func (l listing) spaceAt(dir string) (contract.WorkspaceInfo, bool) {
	i := slices.IndexFunc(l.spaces, func(w contract.WorkspaceInfo) bool { return w.Dir == dir })
	if i < 0 {
		return contract.WorkspaceInfo{}, false
	}
	return l.spaces[i], true
}

// emptySpaces are the groups of the named Workspaces with no conversation in
// the groups given, by name. The filter shows none.
func (l listing) emptySpaces(have []*folderGroup) []*folderGroup {
	if l.show != showAll {
		return nil
	}
	var out []*folderGroup
	for _, w := range l.spaces {
		if !slices.ContainsFunc(have, func(g *folderGroup) bool { return g.dir == w.Dir }) {
			out = append(out, &folderGroup{dir: w.Dir})
		}
	}
	slices.SortStableFunc(out, func(a, b *folderGroup) int {
		x, _ := l.spaceAt(a.dir)
		y, _ := l.spaceAt(b.dir)
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out
}

// latest is the later of two times.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// groupLines are the lines of one group, whose header is of the kind given:
// the header, and the rows unless the group is folded.
func (l listing) groupLines(g *folderGroup, kind itemKind, n folderName) []sideItem {
	head := sideItem{kind: kind, key: "folder:" + g.dir, path: g.dir, name: n.name, near: n.near}
	if w, ok := l.spaceAt(g.dir); ok && kind == itemWorkspace {
		head.key, head.space = "workspace:"+g.dir, w.ID
	}
	if l.folded[g.dir] {
		head.folded, head.tally = true, l.tallyOf(g.rows)
		return []sideItem{head}
	}
	lines := []sideItem{head}
	for _, s := range g.rows {
		lines = append(lines, sideItem{kind: itemRow, key: s.ID, row: s, path: g.dir, grouped: true})
	}
	return lines
}

// folderName is how a folder is called: its name, and the name of its parent
// when another folder in the list has the same name.
type folderName struct{ name, near string }

// folderNames names the folders of the groups. Two folders of one name each
// carry the name of their parent too.
func folderNames(groups []*folderGroup, home string) map[string]folderName {
	count := map[string]int{}
	for _, g := range groups {
		count[folderBase(g.dir, home)]++
	}
	names := make(map[string]folderName, len(groups))
	for _, g := range groups {
		n := folderName{name: folderBase(g.dir, home)}
		if count[n.name] > 1 && g.dir != home && g.dir != "" {
			n.near = folderBase(filepath.Dir(g.dir), home)
		}
		names[g.dir] = n
	}
	return names
}

// noFolder is how the window calls the place of a conversation that works in
// no folder of the person.
const noFolder = "No folder"

// folderBase is the last name of a folder's path, "Home" for the person's home
// folder, and noFolder for none.
func folderBase(dir, home string) string {
	switch dir {
	case "":
		return noFolder
	case home:
		return "Home"
	}
	return filepath.Base(dir)
}

// twoLines makes a row of each Session that names its folder under its
// title, as the lists with no folder groups do.
func (l listing) twoLines(list []contract.SessionInfo) []sideItem {
	items := make([]sideItem, 0, len(list))
	for _, s := range list {
		items = append(items, sideItem{kind: itemRow, key: s.ID, row: s, sub: l.placeOf(s)})
	}
	return items
}

// placeOf is the words a row that takes two lines puts under its title: the
// name of its named Workspace, or of its folder.
func (l listing) placeOf(s contract.SessionInfo) string {
	if w, ok := l.spaceAt(s.Workspace); ok {
		return w.Name
	}
	return folderBase(s.Workspace, l.home)
}

// toggled is folded with dir in it when it was not, and without it when it
// was. It leaves folded as it is.
func toggled(folded []string, dir string) []string {
	if i := slices.Index(folded, dir); i >= 0 {
		return slices.Delete(slices.Clone(folded), i, i+1)
	}
	return append(slices.Clone(folded), dir)
}

// foldedSet is the folders of folded as a set.
func foldedSet(folded []string) map[string]bool {
	set := make(map[string]bool, len(folded))
	for _, dir := range folded {
		set[dir] = true
	}
	return set
}
