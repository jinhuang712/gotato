package window

import (
	"maps"
	"path/filepath"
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

// reveal unfolds what hides a conversation in the list as it is grouped:
// Pinned for a pinned one, and for any other its folder or its day.
func (a *App) reveal(id string) {
	s, ok := a.convs.session(id)
	if !ok {
		return
	}
	p := a.prefs.Peek()
	if open := p.unfolded(s, a.cfg.Now()); !samePlaces(p, open) {
		a.prefs.keep(open)
	}
}

// unfolded is the Prefs with the group open that holds a Session, as the
// list is grouped.
func (p Prefs) unfolded(s contract.SessionInfo, now time.Time) Prefs {
	if _, pinned := p.Pinned[s.ID]; pinned {
		p.PinnedFolded = false
		return p
	}
	switch viewGroup.value(p) {
	case groupFolder:
		if slices.Contains(p.Folded, s.Workspace) {
			p.Folded = toggled(p.Folded, s.Workspace)
		}
	case groupDate:
		if at := dayBucket(p.listedAt(s), now); dayFolded(p.Days, at) {
			p.Days = daysWith(p.Days, dayIDs[at], false)
		}
	}
	return p
}

// listedAt is the time the list places a Session by, among the days: when it
// was made while the list is sorted so, else when it last changed.
func (p Prefs) listedAt(s contract.SessionInfo) time.Time {
	if viewSort.value(p) == sortCreated {
		return createdOf(s)
	}
	return s.UpdatedAt
}

// daysWith is days with the date group id folded or not. It leaves days as
// it is.
func daysWith(days map[string]bool, id string, folded bool) map[string]bool {
	out := maps.Clone(days)
	if out == nil {
		out = map[string]bool{}
	}
	out[id] = folded
	return out
}

// samePlaces reports whether two Prefs fold the same groups.
func samePlaces(a, b Prefs) bool {
	return a.PinnedFolded == b.PinnedFolded && slices.Equal(a.Folded, b.Folded) && maps.Equal(a.Days, b.Days)
}

// toggleDay folds a date group, or unfolds it.
func (b *sidebar) toggleDay(id string) {
	at := slices.Index(dayIDs[:], id)
	if at < 0 {
		return
	}
	p := b.a.prefs.Peek()
	p.Days = daysWith(p.Days, id, !dayFolded(p.Days, at))
	b.a.prefs.keep(p)
}

// foldHead builds the header of a group that is the window's own, Pinned or
// a day: a button that folds and unfolds it, with svg before its name when
// it has one. Folded, it shows a chevron and what goes on in the group.
func (b *sidebar) foldHead(it sideItem, top float32, svg *ui.SVG, toggle func()) {
	label := "Fold " + it.name
	if it.folded {
		label = "Unfold " + it.name
	}
	head := ui.ButtonBase().Key(it.key).Label(label).
		Style(style.Height(headHeight), style.Margin(top, 0, 0, 0), style.Padding(0, rowPad), style.Radius(radiusControl), style.NoShrink(true),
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
