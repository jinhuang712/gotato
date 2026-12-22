package window

import (
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the panel that picks where a conversation works, in points: its
// width, how many plain folders it lists, how wide a row's name is before its
// path, and the room between it and its button.
const (
	placeWidth  = 340
	placeRecent = 5
	placeName   = 150
	placeGap    = 4
)

// pickRow is one row of the panel: a named Workspace or a plain folder, by the
// directory a conversation in it works in.
type pickRow struct {
	dir, label, note string
	icon             *ui.SVG
	// picked says it is the place in use, which has a check mark.
	picked bool
}

// placeTip says what the button that names a conversation's place is of.
const placeTip = "Where this conversation works"

// placeButton builds the button that names where a new conversation works:
// the icon and the name of the Workspace, or the folder, and the panel that
// picks another.
func (a *App) placeButton() {
	b := ui.ButtonBase().Key("workspace").Tooltip(placeTip).
		Style(s.Height(controlHeight), s.Padding(0, padControl, 0, padControl), s.Radius(radiusControl), s.FontSize(sizeCaption), s.TextColor(a.look.muted),
			s.When(a.spaces.pickOpen, s.Background(a.look.fill)), ground)
	b.Children(func() {
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.DynamicOn(func() *ui.SVG { return a.placeIcon(a.workspaceOf(a.conv())) }, func(svg *ui.SVG) {
				ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize))
			})
			ui.Text(a.folder).Style(s.SingleLine(true))
		})
	})
	a.placePanel(b, ui.SideTop)
}

// placePanel opens the panel that picks where the conversation works at a
// side of its button b, by a click on it.
func (a *App) placePanel(b ui.Element, side ui.Side) {
	closeWithButton(a.spaces.pickOpen)
	b.OnClick(func() { a.spaces.pickOpen.Set(!a.spaces.pickOpen.Peek()) })
	a.popover(b, a.spaces.pickOpen, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(s.Margin(panelGap, 0), s.Padding(panelPad), s.Width(placeWidth), panelMotion).FocusGroup(ui.Vertical)
		ui.Dynamic(a.placeRows)
	}, ui.Placement{Side: side, Align: s.Start, Offset: placeGap})
}

// inSpace says the place a conversation works in is a named Workspace. A
// binding that calls it follows the choice.
func (a *App) inSpace() bool {
	_, ok := a.spaceByDir(a.workspaceOf(a.conv()))
	return ok
}

// places are the rows of the panel: the named Workspaces, and the last plain
// folders that conversations worked in, with the folder picked before them
// when it is not one of them, and no folder after them.
func (a *App) places() (spaces, folders []pickRow) {
	for _, w := range a.spaces.list.Get().Workspaces {
		spaces = append(spaces, pickRow{dir: w.Dir, label: w.Name, icon: iconWorkspace})
	}
	picked := a.workspaceOf(a.conv())
	dirs := []string{}
	for _, info := range a.sessions.Get() {
		dir := info.Workspace
		if _, named := a.spaceByDir(dir); dir != "" && !named && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	dirs = dirs[:min(len(dirs), placeRecent)]
	if _, named := a.spaceByDir(picked); !named && picked != "" && !slices.Contains(dirs, picked) {
		dirs = append([]string{picked}, dirs...)
	}
	for _, dir := range dirs {
		folders = append(folders, pickRow{dir: dir, label: folderBase(dir, a.cfg.Home), note: a.short(dir), icon: iconFolder})
	}
	return spaces, append(folders, pickRow{label: noFolder, icon: iconNoFolder})
}

// placeRows builds the rows of the panel: the Workspaces and the folders, the
// two ways to make a choice of one's own, and the way to the place in use,
// each group under a line. The row of the place in use takes the focus as the
// panel opens. No place is offered while a Run goes, which keeps its folder.
func (a *App) placeRows() {
	spaces, folders := a.places()
	picked := a.workspaceOf(a.conv())
	ui.Show(a.running, func() {
		ui.Text("The folder can change once the task ends.").Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.Padding(gapTight, menuPad))
	})
	all := append(slices.Clone(spaces), folders...)
	focus := slices.IndexFunc(all, func(p pickRow) bool { return p.dir == picked })
	for i, p := range all {
		if i == len(spaces) && i > 0 {
			a.panelRule()
		}
		p.picked = p.dir == picked
		row := a.placeRow("place-"+p.dir, p)
		if i == max(focus, 0) {
			row.AutoFocus()
		}
		row.Disabled(a.running).OnClick(func() { a.pickPlace(p.dir) })
	}
	a.panelRule()
	a.placeActions()
	a.placeVisit(picked)
}

// panelRule builds the line between two groups of a panel's rows.
func (a *App) panelRule() {
	ui.Box().Style(s.Height(1), s.Margin(panelPad, 0), s.Background(a.look.line))
}

// placeActions builds the two ways to choose a place of one's own: a folder,
// with the system's dialog, and a new Workspace.
func (a *App) placeActions() {
	if a.cfg.PickFolder != nil {
		a.placeRow("choose-folder", pickRow{label: "Choose folder…", icon: iconFolder}).Disabled(a.running).OnClick(func() {
			a.spaces.pickOpen.Set(false)
			a.pickWorkspace()
		})
	}
	a.placeRow("new-workspace", pickRow{label: "New Workspace…", icon: iconWorkspace}).Disabled(a.running).OnClick(func() {
		a.spaces.pickOpen.Set(false)
		a.openNewWorkspace()
	})
}

// placeVisit builds the way to the place in use: the view of a Workspace, or
// a folder in Finder. No folder has none.
func (a *App) placeVisit(dir string) {
	row := pickRow{label: "Reveal in Finder", icon: menuLaunch}
	// [SECURITY] opening a folder that is an app would run it, so the folder is shown and not opened.
	visit := a.cfg.Reveal
	if w, ok := a.spaceByDir(dir); ok {
		row, visit = pickRow{label: "Open Workspace", icon: iconWorkspace}, func(string) { a.openWorkspace(w.ID) }
	}
	if dir == "" || visit == nil {
		return
	}
	a.panelRule()
	a.placeRow("visit", row).OnClick(func() {
		a.spaces.pickOpen.Set(false)
		visit(dir)
	})
}

// placeRow builds one row of the panel: an icon, a name, the path in the
// muted color when the place has one, and a check mark at the end while it
// is the place in use.
func (a *App) placeRow(key string, p pickRow) ui.Element {
	return ui.ButtonBase().Key(key).Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(a.look.text), s.Disabled(s.Opacity(alphaMuted)), rowGround).FocusRing(false).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
				ui.Icon(p.icon).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(a.look.text2))
				ui.Text(p.label).Style(s.SingleLine(true), s.MinWidth(0), s.MaxWidth(placeName))
				if p.note != "" {
					ui.Text(p.note).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
				} else {
					ui.Spacer()
				}
				if p.picked {
					ui.Icon(iconCheck).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(a.look.text2))
				}
			})
		})
}

// pickPlace makes the conversation work in dir, and closes the panel.
func (a *App) pickPlace(dir string) {
	a.spaces.pickOpen.Set(false)
	a.workIn(a.conv(), dir)
}

// folderIn is the bound folder of a Workspace that holds dir, written in
// full: the deepest, when several do. It is false when none does.
func (a *App) folderIn(w contract.WorkspaceInfo, dir string) (string, bool) {
	root := ""
	for _, f := range w.Folders {
		folder := a.expand(f.Path)
		if rel, err := filepath.Rel(folder, dir); err == nil && filepath.IsLocal(rel) && len(folder) > len(root) {
			root = folder
		}
	}
	return root, root != ""
}
