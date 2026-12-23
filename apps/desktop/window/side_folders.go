package window

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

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
	var dirs []string
	for _, g := range l.collect(list) {
		dirs = append(dirs, g.dir)
		if _, ok := l.places.byDir(g.dir); ok {
			named = append(named, g)
		} else {
			plain = append(plain, g)
		}
	}
	for _, g := range l.emptySpaces(named) {
		dirs, named = append(dirs, g.dir), append(named, g)
	}
	names := l.places.names(dirs)
	l.sortGroups(named, names)
	l.sortGroups(plain, names)
	var items []sideItem
	for _, g := range slices.Concat(named, plain) {
		items = append(items, l.groupLines(g, names[g.dir])...)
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
func (l listing) sortGroups(groups []*folderGroup, names map[string]placeName) {
	place := func(g *folderGroup) int {
		if i := slices.Index(l.prefs.SideOrder, g.dir); i >= 0 {
			return i
		}
		if len(g.rows) == 0 {
			return len(l.prefs.SideOrder) + 1
		}
		return len(l.prefs.SideOrder)
	}
	by := viewSort.value(l.prefs)
	slices.SortStableFunc(groups, func(a, b *folderGroup) int {
		if c := place(a) - place(b); c != 0 {
			return c
		}
		switch by {
		case sortCreated:
			return b.newest.Compare(a.newest)
		case sortName:
			return strings.Compare(strings.ToLower(names[a.dir].name), strings.ToLower(names[b.dir].name))
		}
		return b.active.Compare(a.active)
	})
}

// emptySpaces are the groups of the named Workspaces with no conversation in
// the groups given, by name. The filter shows none.
func (l listing) emptySpaces(have []*folderGroup) []*folderGroup {
	if viewShow.value(l.prefs) != showAll {
		return nil
	}
	var out []*folderGroup
	for _, w := range slices.SortedStableFunc(slices.Values(l.places.spaces), spacesByName) {
		if !slices.ContainsFunc(have, func(g *folderGroup) bool { return g.dir == w.Dir }) {
			out = append(out, &folderGroup{dir: w.Dir})
		}
	}
	return out
}

// groupLines are the lines of the group of a folder called n: its header, and the
// rows unless the group is folded.
func (l listing) groupLines(g *folderGroup, n placeName) []sideItem {
	head := sideItem{kind: itemFolder, key: "folder:" + g.dir, path: g.dir, placeName: n}
	if w, ok := l.places.byDir(g.dir); ok {
		head.kind, head.key, head.space = itemWorkspace, "workspace:"+g.dir, w.ID
	}
	if slices.Contains(l.prefs.Folded, g.dir) {
		head.folded, head.tally = true, l.tallyOf(g.rows)
		return []sideItem{head}
	}
	lines := []sideItem{head}
	for _, s := range g.rows {
		lines = append(lines, sideItem{kind: itemRow, key: s.ID, session: s.ID, path: g.dir, grouped: true})
	}
	return lines
}

// fold folds the group of a folder.
func (p *Prefs) fold(dir string) {
	if !slices.Contains(p.Folded, dir) {
		p.Folded = append(p.Folded, dir)
	}
}

// unfold opens the group of a folder.
func (p *Prefs) unfold(dir string) {
	p.Folded = slices.DeleteFunc(p.Folded, func(folded string) bool { return folded == dir })
}

// reveal unfolds what hides a conversation in the list as it is grouped:
// Pinned for a pinned one, and for any other its folder or its day.
func (a *App) reveal(id string) {
	s, ok := a.convs.session(id)
	if !ok {
		return
	}
	if open := a.prefs.Peek().opens(s, a.now()); open != nil {
		a.prefs.change(open)
	}
}

// opens is the edit that opens the folded group that hides a Session, as the list
// is grouped, or nil when none hides it.
func (p Prefs) opens(s contract.SessionInfo, now time.Time) func(p *Prefs) {
	if _, pinned := p.Pinned[s.ID]; pinned {
		if p.PinnedFolded {
			return func(edited *Prefs) { edited.PinnedFolded = false }
		}
		return nil
	}
	switch viewGroup.value(p) {
	case groupFolder:
		if slices.Contains(p.Folded, s.Workspace) {
			return func(edited *Prefs) { edited.unfold(s.Workspace) }
		}
	case groupDate:
		if at := dayBucket(p.listedAt(s, s.UpdatedAt), now); dayFolded(p.Days, at) {
			return func(edited *Prefs) { put(&edited.Days, dayIDs[at], false) }
		}
	}
	return nil
}

// listedAt is the time the list places a Session by, among the days: when it was
// made while the list is sorted so, else changed, when it last changed as the list
// orders by it.
func (p Prefs) listedAt(s contract.SessionInfo, changed time.Time) time.Time {
	if viewSort.value(p) == sortCreated {
		return createdOf(s)
	}
	return changed
}

// toggleDay folds a date group, or unfolds it.
func (b *sidebar) toggleDay(id string) {
	at := slices.Index(dayIDs[:], id)
	if at < 0 {
		return
	}
	folded := !dayFolded(b.a.prefs.Peek().Days, at)
	b.a.prefs.change(func(p *Prefs) { put(&p.Days, id, folded) })
}

// foldHead builds the header of a group that is the window's own, Pinned or
// a day: a button that folds and unfolds it, with svg before its name when
// it has one. Folded, it shows a chevron and what goes on in the group.
func (b *sidebar) foldHead(it sideItem, svg *ui.SVG, toggle func()) {
	label := "Fold " + it.name
	if it.folded {
		label = "Unfold " + it.name
	}
	head := ui.ButtonBase().Key(it.key).Label(label).
		Style(style.Height(headHeight), style.Margin(it.headTop(), 0, 0, 0), style.Padding(0, rowPad), style.Radius(radiusControl), style.NoShrink(true),
			style.TextColor(b.a.look.muted), ground)
	if it.folded {
		head.Tooltip(it.tally.words())
	}
	head.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(headGap)).Children(func() {
			if svg != nil {
				ui.Icon(svg).Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true))
			}
			b.a.headName(it.name)
			if !it.folded {
				return
			}
			ui.Icon(iconRight).Style(style.Width(chevronSize), style.Height(chevronSize), style.NoShrink(true))
			ui.Spacer()
			b.foldedEnd(it)
		})
	})
	head.OnClick(toggle)
}
