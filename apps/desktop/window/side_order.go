package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// heldGroup is a group on the pointer, by its folder.
type heldGroup string

// liftedMost is how much of a group shows on the pointer, in points.
const liftedMost = 320

// ordering is the drag of a group by its header to another place among the
// groups of its kind.
type ordering struct {
	prefs *preferences
	side  *sidebar

	// up is the group on the pointer, or on its way down as landing says, or
	// nil.
	up      *ui.Signal[*heldGroup]
	landing *ui.Signal[bool]
	// tried is the order of the folders the drag shows, or nil, and last the
	// one it showed as it ended: the toolkit tells of the end before the drop.
	tried *ui.Signal[[]string]
	last  []string
	// box is where the header was picked up, grip how far under its top the
	// pointer holds it once it moved, at how far down the window the pointer
	// is, and left where the group was let go.
	box     ui.Rect
	grip    float32
	gripped bool
	at      *ui.Signal[float32]
	left    float32
	// way is how far a group that was let go came to its place, from 0 to 1. aloft
	// makes it, before any group can be picked up.
	way *ui.Animated
	// heads are the lines of the list that hold a header, by their folder.
	heads map[string]ui.Element
	// list is the list the groups stand in, once it is built.
	list orderedList
}

// orderedList is what a drag needs of the list whose groups it orders.
type orderedList struct {
	// shown are the lines, tall how tall one is with the room after it, and tick
	// what their ages follow.
	shown func() []sideItem
	tall  func(it sideItem) float32
	tick  *ui.Signal[int]
	// glide sets how the lines go to their places as their order changes.
	glide func(ui.Animation)
}

// newOrdering returns a drag of no group.
func newOrdering(prefs *preferences, side *sidebar) ordering {
	return ordering{prefs: prefs, side: side, up: ui.NewSignalFunc[*heldGroup](nil, nil), landing: ui.NewSignal(false), tried: ui.NewSignalFunc[[]string](nil, nil),
		at: ui.NewSignal(float32(0)), heads: map[string]ui.Element{}, list: orderedList{shown: func() []sideItem { return nil }}}
}

// dirs is the order the person gave the folders, or the one a drag shows. A
// binding that calls it follows both.
func (o *ordering) dirs() []string {
	if tried := o.tried.Get(); tried != nil {
		return tried
	}
	return o.prefs.Get().SideOrder
}

// lifted reports whether a line of the list belongs to the group on the
// pointer. A binding that calls it follows the drag.
func (o *ordering) lifted(it sideItem) bool {
	up := o.up.Get()
	return up != nil && it.dragged() && it.path == string(*up)
}

// dragged reports whether a line goes with its group as that is dragged.
func (it sideItem) dragged() bool {
	return !it.aloft && (it.headsFolder() || it.kind == itemRow && it.grouped)
}

// dragHead lets a group be dragged by its header to another place. The group
// goes with the pointer while the list keeps room for it where it would go.
// Let go beside the list, it goes there too, and Escape takes it back.
func (o *ordering) dragHead(head ui.Element, it sideItem) {
	if it.aloft {
		return
	}
	// The toolkit draws a copy of what is dragged under the pointer: it is
	// clear, since the window draws the whole group itself.
	head.Style(style.When(func() bool { return o.lifted(it) }, style.Opacity(0)))
	head.DragFrom(func() any { return heldGroup(it.path) }).
		OnDragMissed(func(ui.Point) { o.keep() }).
		OnDragging(func(on bool) {
			if on {
				o.liftGroup(it.path, head.LayoutBounds())
			} else {
				o.landGroup()
			}
		})
}

// takeGroups lets a line of the list, whose element is el, take the group
// dragged over it.
func (o *ordering) takeGroups(el ui.Element, it sideItem) {
	if it.headsFolder() {
		o.heads[it.path] = el
		ui.OnCleanup(func() {
			if o.heads[it.path] == el {
				delete(o.heads, it.path)
			}
		})
	} else if it.dragged() {
		// dragHead hides the header itself and leaves the divider in the list.
		el.Style(style.When(func() bool { return o.lifted(it) }, style.Opacity(0)))
	}
	el.OnDragMove(func(g heldGroup, at ui.Point) {
		o.carryGroup(at)
		o.passOver(string(g), it.key, at.Y-el.LayoutBounds().Y)
	}).OnDrop(func(heldGroup, ui.Point) { o.keep() })
}

// takeBackground tracks the pointer in the gaps between rows, including
// while they move, and in the space below the last row.
func (o *ordering) takeBackground(list ui.Element, place *ui.ScrollState) {
	list.OnDragMove(func(g heldGroup, at ui.Point) {
		o.carryGroup(at)
		o.passOver(string(g), "", at.Y-list.LayoutBounds().Y+place.Y())
	}).OnDrop(func(heldGroup, ui.Point) { o.keep() })
}

// takeBeside lets the window take the group dragged beside the list, which
// stays where the list last showed it.
func (o *ordering) takeBeside(window ui.Element) {
	window.OnDragMove(func(_ heldGroup, at ui.Point) { o.carryGroup(at) }).
		OnDrop(func(heldGroup, ui.Point) { o.keep() })
}

// liftGroup picks up the group of a folder by its header, which stands at box.
func (o *ordering) liftGroup(dir string, box ui.Rect) {
	up := heldGroup(dir)
	o.box, o.gripped, o.last = box, false, nil
	o.list.glide(foldMotion)
	o.at.Set(box.Y)
	o.landing.Set(false)
	o.tried.Set(nil)
	o.up.Set(&up)
}

// carryGroup moves the group with the pointer.
func (o *ordering) carryGroup(at ui.Point) {
	if !o.gripped {
		o.gripped, o.grip = true, at.Y-o.box.Y
	}
	o.at.Set(at.Y - o.grip)
}

// landGroup sends the group on the pointer to its place in the list: the one
// before the drag, unless a drop keeps the new one.
func (o *ordering) landGroup() {
	o.last, o.left = o.tried.Peek(), o.at.Peek()
	o.tried.Set(nil)
	o.way.Jump(0)
	o.way.Set(1)
	o.landing.Set(true)
}

// aloftAt is how far down the window the header of the group on the pointer
// stands.
func (o *ordering) aloftAt() float32 {
	if !o.landing.Get() {
		return o.at.Get()
	}
	way := o.way.Get()
	head, ok := o.heads[string(*o.up.Peek())]
	if !ok {
		return o.left
	}
	to := head.LayoutBounds()
	return mix(o.left, to.Y+to.H-headHeight, way)
}

// aloft builds the group on the pointer, over the window.
func (o *ordering) aloft() {
	o.way = ui.NewAnimated(1, cardMotion)
	ui.Watch(func() bool { return o.landing.Get() && o.way.Settled() }, func(down, _ bool) {
		if down {
			o.landing.Set(false)
			o.up.Set(nil)
			// A glide builds more of a long list as its view changes, so it
			// lasts no longer than the drag.
			o.list.glide(atOnce)
		}
	})
	ui.Show(func() bool { return o.up.Get() != nil }, func() {
		ui.Overlay(func() {
			ui.Column().IgnoreInput(true).Style(style.Position(style.Absolute), style.Left(o.box.X), style.Width(o.box.W), style.MaxHeight(liftedMost), style.Overflow(style.Clip),
				style.Gap(sideRowGap), style.Radius(radiusControl), style.Background(colors.raised),
				style.When(func() bool { return !o.landing.Get() }, floatShadow), style.Enter(style.Shadow(style.BoxShadow{})),
				ui.Animate(&ui.Transition{Animation: foldMotion, Shadow: true}),
				style.Dynamic(func() style.Attr { return style.Top(o.aloftAt() - headTopFirst) })).
				Children(o.aloftLines)
		})
	})
}

// aloftLines builds the lines of the group on the pointer, as many as show.
func (o *ordering) aloftLines() {
	tall := float32(0)
	for _, it := range o.list.shown() {
		if tall > liftedMost {
			return
		}
		if !ui.Untrack(func() bool { return o.lifted(it) }) {
			continue
		}
		tall += o.list.tall(it)
		it.aloft, it.first = true, it.kind != itemRow
		o.side.sideRow(it, o.list.tick)
	}
}

// groupSpan is a group of the list: its header, its folder, and how far down
// the list it starts and ends, in points.
type groupSpan struct {
	kind     itemKind
	dir      string
	from, to float32
}

// spans are the groups of the list that can be dragged, and how far down the
// list the line key starts, or zero for the list itself.
func (o *ordering) spans(key string) (groups []groupSpan, line float32) {
	var at float32
	for _, it := range o.list.shown() {
		if it.key == key {
			line = at
		}
		if it.headsFolder() {
			groups = append(groups, groupSpan{kind: it.kind, dir: it.path, from: at})
		}
		at += o.list.tall(it)
		if it.dragged() {
			groups[len(groups)-1].to = at
		}
	}
	return groups, line
}

// passOver shows the group of dir where it would go with the pointer y points
// below the top of the line key: after each group of its kind whose middle is
// above the pointer. Workspaces stay over the folders.
func (o *ordering) passOver(dir, key string, y float32) {
	groups, line := o.spans(key)
	from := slices.IndexFunc(groups, func(g groupSpan) bool { return g.dir == dir })
	if from < 0 {
		return
	}
	held := groups[from]
	to := slices.IndexFunc(groups, func(g groupSpan) bool { return g.kind == held.kind })
	order := make([]string, 0, len(groups))
	for i, g := range groups {
		if i == from {
			continue
		}
		order = append(order, g.dir)
		if g.kind == held.kind && (g.from+g.to)/2 < line+y {
			to = len(order)
		}
	}
	if to == from {
		return
	}
	o.tried.Set(slices.Insert(order, to, dir))
}

// keep keeps the order a group was let go in. The folders the list does not
// show keep their places.
func (o *ordering) keep() {
	if o.last == nil {
		return
	}
	o.prefs.change(func(p *Prefs) { p.SideOrder = reordered(p.SideOrder, o.last) })
}

// reordered is the order before with the folders of shown in the order of
// shown, in the places they had together, and the new ones last.
func reordered(before, shown []string) []string {
	out := make([]string, 0, len(before)+len(shown))
	rest := shown
	for _, dir := range before {
		if slices.Contains(shown, dir) {
			dir, rest = rest[0], rest[1:]
		}
		out = append(out, dir)
	}
	return append(out, rest...)
}

// resetItem adds the entry that gives the order of the groups back to the
// view, while the person has one of their own.
func (o *ordering) resetItem(m *letterMenu) {
	if len(o.prefs.Peek().SideOrder) == 0 {
		return
	}
	m.Item("Reset order", ui.KeyE).OnClick(func() {
		o.prefs.change(func(p *Prefs) { p.SideOrder = nil })
	})
}
