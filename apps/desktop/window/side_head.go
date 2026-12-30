package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a group's header, in points: its height, the room over it, the
// size of the small plus and of the chevron, and how faint and how wide the name
// of a parent folder is.
const (
	headHeight     = 26
	headTop        = 4
	plusSize       = 22
	chevronSize    = 11
	nearAlphaLight = 0.7
	nearAlphaDark  = 0.9
	nearWidth      = 80
)

var (
	// iconPlus is the small plus that starts a conversation in a group's folder.
	iconPlus = icon(`<path d="M8 3.75v8.5M3.75 8h8.5"/>`)
	// nearInk distinguishes the parent when two folders share a name.
	nearInk = style.LightDark(lightColors.muted.Alpha(nearAlphaLight), darkColors.muted.Alpha(nearAlphaDark))
	// headLook is the look of the button every header is.
	headLook = style.Of(style.Padding(0, rowPad), style.Radius(radiusControl), style.TextColor(colors.muted), ground)
	// yields hides a part of a header while the pointer is on it, for what takes
	// its place.
	yields = style.Of(style.Opacity(1), style.GroupHover(style.Opacity(0)))
)

// sideHead builds the header of a group. A kind of group is made here and
// nowhere else: a group of a new kind adds its case, and its header.
func (b *sidebar) sideHead(it sideItem) {
	switch it.kind {
	case itemFolder:
		b.folderHead(it)
	case itemWorkspace:
		b.spaceHead(it)
	case itemPinned:
		foldHead(it, iconPin, func() { b.folds.change(func(p *Prefs) { p.PinnedFolded = !it.folded }) })
	default:
		foldHead(it, nil, func() { b.folds.change(func(p *Prefs) { put(&p.Days, dayRows[it.day].id, !it.folded) }) })
	}
}

// sideHeadLine builds the line of a header: its title, and what stands at its end.
func sideHeadLine(title, end func()) {
	ui.Row().Style(style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(headGap), style.Margin(0, gapTight, 0, 0)).Children(title)
		end()
	})
}

// foldMark builds the icon of a header, and in its place the chevron while the
// pointer is on the header or the keyboard on fold, the button that folds it.
func (it sideItem) foldMark(fold ui.Element, mark func()) {
	ui.Box().Style(style.Width(iconSize), style.NoShrink(true)).Children(func() {
		ui.Box().Style(yields, style.When(fold.FocusVisible, style.Opacity(0))).Children(mark)
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0), style.Align(style.Center), style.Justify(style.Center),
			style.Opacity(0), style.GroupHover(style.Opacity(1)), style.When(fold.FocusVisible, style.Opacity(1))).Children(it.headChevron)
	})
}

// headChevron draws the chevron of a group: down while the group is open, and
// to the right while it is folded.
func (it sideItem) headChevron() {
	svg := iconChevronDown
	if it.folded {
		svg = iconChevronRight
	}
	iconIn(svg, colors.muted, chevronSize)
}

// groupName builds the name of a group of the list.
func groupName(name string) ui.Element {
	return headName(name).Style(style.TextColor(colors.text2))
}

// folderHead builds the header of a folder's group: a button that folds and
// unfolds the group, and over its end a plus that starts a conversation in
// the folder while the pointer or the keyboard is on the header.
func (b *sidebar) folderHead(it sideItem) {
	bar := ui.Row().Key(it.key).Group().Style(style.Height(headHeight), style.Margin(headTop, 0, 0, 0), style.NoShrink(true))
	b.order.dragHead(bar, it)
	bar.Children(func() {
		head := ui.ButtonBase().Key("fold").Expanded(!it.folded).Style(headLook, style.Grow(1), style.MinWidth(0), style.Height(style.Fill))
		if it.path != "" {
			besideSidebar(head.Tooltip(b.a.short(it.path)))
		}
		head.Children(func() { b.folderLine(head, it) })
		head.OnClick(func() { b.toggleFold(it.path) })
		b.headMenu(head, it.path)
		b.newHere(it.path)
	})
}

// Conversations is a sidebar group. The folder picker keeps its dashed folder.
var iconConversations = icon(`<path d="M10.25 4.25v-.5a1.5 1.5 0 0 0-1.5-1.5h-5a1.5 1.5 0 0 0-1.5 1.5v6.5L3.9 8.7"/><path d="M7.75 6.75h4.5a1.5 1.5 0 0 1 1.5 1.5v5.5L11.75 12h-4a1.5 1.5 0 0 1-1.5-1.5V8.25a1.5 1.5 0 0 1 1.5-1.5z"/>`)

func (p places) groupIcon(dir string) symbol {
	if dir == "" {
		return mono(iconConversations)
	}
	return p.icon(dir)
}

func sidePlaceMark(mark symbol, size float32) {
	name := "Workspace"
	switch mark.svg {
	case iconFolder:
		name = "Folder"
	case iconConversations:
		name = noFolder
	}
	markSlot(func() {
		mark.draw(size).Label(name).Style(style.TextColor(colors.muted))
	})
}

// folderLine builds what a folder's header, whose button is fold, shows: its icon,
// its name, and the name of its parent when another folder has the same name.
func (b *sidebar) folderLine(fold ui.Element, it sideItem) {
	a := b.a
	sideHeadLine(func() {
		it.foldMark(fold, func() {
			ui.DynamicOn(func() symbol { return a.spaces.places().groupIcon(it.path) }, headMark)
		})
		groupName(it.name)
		if it.near != "" {
			ui.Text(it.near).Style(style.FontSize(sizeCaption), style.TextColor(nearInk), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(nearWidth))
		}
	}, func() { yieldingEnd(it) })
}

// yieldingEnd builds the end of a header that has a plus. It keeps the room of
// the plus, so that a long name ends before it. In a folded group it says what
// goes on there, which gives its place to the plus while the header is under the
// pointer or the keyboard.
func yieldingEnd(it sideItem) {
	ui.Row().Style(style.NoShrink(true), style.MinWidth(plusSize-padPlus), style.Justify(style.End),
		yields, style.GroupFocusWithin(style.Opacity(0))).Children(func() {
		foldedEnd(it)
	})
}

// newHere builds the plus over the end of a header: it starts a conversation
// that works in the folder.
func (b *sidebar) newHere(dir string) {
	besideSidebar(ui.ButtonBase().Key("here").Label("New conversation here").Tooltip("New conversation here")).
		Style(style.Position(style.Absolute), style.Top((headHeight-plusSize)/2), style.Right(rowPad-padPlus), style.Width(plusSize), style.Height(plusSize),
			style.Radius(radiusControl-padPlus), style.Align(style.Center), style.Justify(style.Center), style.TextColor(colors.text2), ground,
			onItsRow).
		Children(func() { ui.Icon(iconPlus).Style(style.Width(iconSize-2), style.Height(iconSize-2)) }).
		OnClick(func() { b.a.startNewIn(dir) })
}

// padPlus is how far the plus reaches over the room at the end of a header.
const padPlus = 4

// headMenu gives a folder's header its menu: start a conversation in the
// folder, copy its path, and show it in Finder, in the order of every menu
// of a path.
func (b *sidebar) headMenu(head ui.Element, dir string) {
	a := b.a
	c := ui.Current()
	a.popups.contextMenu(head, func(m *letterMenu) {
		m.Item("New conversation here", ui.KeyN).Icon(iconCompose).OnClick(func() { a.startNewIn(dir) })
		a.opener.pathItems(m, c, dir)
		b.order.resetItem(m)
	})
}

// startNewIn opens an empty conversation with the folder dir picked, or no
// folder when dir is "".
func (a *App) startNewIn(dir string) {
	a.startNew()
	a.spaces.workIn(nil, dir)
}

// toggleFold folds the group of a folder, or unfolds it.
func (b *sidebar) toggleFold(dir string) {
	edit := foldFolder
	if slices.Contains(ui.Untrack(b.folds.shown).Folded, dir) {
		edit = unfoldFolder
	}
	b.folds.change(func(p *Prefs) { edit(p, dir) })
}

// foldLabel names the action and its group for a screen reader.
func (it sideItem) foldLabel() string {
	if it.folded {
		return "Unfold " + it.name
	}
	return "Fold " + it.name
}

// foldHead builds the header of a group that is the window's own, Pinned or
// a day: a button that folds and unfolds it, with svg before its name when
// it has one. A day has none, and its name stands in line with the others.
func foldHead(it sideItem, svg *ui.SVG, toggle func()) {
	head := ui.ButtonBase().Key(it.key).Group().Label(it.foldLabel()).Expanded(!it.folded).
		Style(headLook, style.Height(headHeight), style.Margin(headTop, 0, 0, 0), style.NoShrink(true))
	if it.folded {
		besideSidebar(head.Tooltip(it.tally.words()))
	}
	head.Children(func() {
		sideHeadLine(func() {
			it.foldMark(head, func() {
				markSlot(func() {
					if svg != nil {
						mono(svg).draw(headIcon)
					}
				})
			})
			groupName(it.name)
		}, func() { foldedEnd(it) })
	})
	head.OnClick(toggle)
}
