package window

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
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
func (s *spaceState) placeButton() {
	b := ui.ButtonBase().Key("workspace").Tooltip(placeTip).
		Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.Radius(radiusControl), style.FontSize(sizeCaption), style.TextColor(s.a.look.muted),
			style.When(s.pickOpen, style.Background(s.a.look.fill)), ground)
	b.Children(func() {
		ui.Row().Style(style.Gap(gapTight)).Children(func() {
			ui.DynamicOn(func() *ui.SVG { return s.placeIcon(s.a.workspaceOf(s.a.convs.current())) }, func(svg *ui.SVG) {
				ui.Icon(svg).Style(style.Width(iconSize), style.Height(iconSize))
			})
			ui.Text(s.a.folder).Style(style.SingleLine(true))
		})
	})
	s.placePanel(b, ui.SideTop)
}

// placePanel opens the panel that picks where the conversation works at a
// side of its button b, by a click on it.
func (s *spaceState) placePanel(b ui.Element, side ui.Side) {
	closeWithButton(s.pickOpen)
	b.OnClick(func() { s.pickOpen.Set(!s.pickOpen.Peek()) })
	s.a.popups.popover(b, s.pickOpen, func(panel ui.Element) {
		s.a.floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Padding(panelPad), style.Width(placeWidth), panelMotion).FocusGroup(ui.Vertical)
		ui.Dynamic(s.placeRows)
	}, ui.Placement{Side: side, Align: style.Start, Offset: placeGap})
}

// inSpace says the place a conversation works in is a named Workspace. A
// binding that calls it follows the choice.
func (s *spaceState) inSpace() bool {
	_, ok := s.byDir(s.a.workspaceOf(s.a.convs.current()))
	return ok
}

// places are the rows of the panel: the named Workspaces, and the last plain
// folders that conversations worked in, with the folder picked before them
// when it is not one of them, and no folder after them.
func (s *spaceState) places() (spaces, folders []pickRow) {
	for _, w := range s.list.Get().Workspaces {
		spaces = append(spaces, pickRow{dir: w.Dir, label: w.Name, icon: iconWorkspace})
	}
	picked := s.a.workspaceOf(s.a.convs.current())
	dirs := []string{}
	for _, info := range s.a.convs.sessions.Get() {
		dir := info.Workspace
		if _, named := s.byDir(dir); dir != "" && !named && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	dirs = dirs[:min(len(dirs), placeRecent)]
	if _, named := s.byDir(picked); !named && picked != "" && !slices.Contains(dirs, picked) {
		dirs = append([]string{picked}, dirs...)
	}
	for _, dir := range dirs {
		folders = append(folders, pickRow{dir: dir, label: folderBase(dir, s.a.cfg.Home), note: s.a.short(dir), icon: iconFolder})
	}
	return spaces, append(folders, pickRow{label: noFolder, icon: iconNoFolder})
}

// placeRows builds the rows of the panel: the Workspaces and the folders, the
// two ways to make a choice of one's own, and the way to the place in use,
// each group under a line. The row of the place in use takes the focus as the
// panel opens. No place is offered while a Run goes, which keeps its folder.
func (s *spaceState) placeRows() {
	spaces, folders := s.places()
	picked := s.a.workspaceOf(s.a.convs.current())
	ui.Show(s.a.convs.running, func() {
		ui.Text("The folder can change once the task ends.").Style(style.FontSize(sizeCaption), style.TextColor(s.a.look.muted), style.Padding(gapTight, menuPad))
	})
	all := append(slices.Clone(spaces), folders...)
	focus := slices.IndexFunc(all, func(p pickRow) bool { return p.dir == picked })
	for i, p := range all {
		if i == len(spaces) && i > 0 {
			s.a.panelRule()
		}
		p.picked = p.dir == picked
		row := s.placeRow("place-"+p.dir, p)
		if i == max(focus, 0) {
			row.AutoFocus()
		}
		row.Disabled(s.a.convs.running).OnClick(func() { s.pickPlace(p.dir) })
	}
	s.a.panelRule()
	s.placeActions()
	s.placeVisit(picked)
}

// placeActions builds the two ways to choose a place of one's own: a folder,
// with the system's dialog, and a new Workspace.
func (s *spaceState) placeActions() {
	if s.a.cfg.PickFolder != nil {
		s.placeRow("choose-folder", pickRow{label: "Choose folder…", icon: iconFolder}).Disabled(s.a.convs.running).OnClick(func() {
			s.pickOpen.Set(false)
			s.pickFolder()
		})
	}
	s.placeRow("new-workspace", pickRow{label: "New Workspace…", icon: iconWorkspace}).Disabled(s.a.convs.running).OnClick(func() {
		s.pickOpen.Set(false)
		s.openNew()
	})
}

// placeVisit builds the way to the place in use: the view of a Workspace, or
// a folder in Finder. No folder has none.
func (s *spaceState) placeVisit(dir string) {
	row := pickRow{label: "Reveal in Finder", icon: menuLaunch}
	// [SECURITY] opening a folder that is an app would run it, so the folder is shown and not opened.
	visit := s.a.opener.reveal
	if w, ok := s.byDir(dir); ok {
		row, visit = pickRow{label: "Open Workspace", icon: iconWorkspace}, func(string) { s.open(w.ID) }
	}
	if dir == "" || visit == nil {
		return
	}
	s.a.panelRule()
	s.placeRow("visit", row).OnClick(func() {
		s.pickOpen.Set(false)
		visit(dir)
	})
}

// placeRow builds one row of the panel: an icon, a name, the path in the
// muted color when the place has one, and a check mark at the end while it
// is the place in use.
func (s *spaceState) placeRow(key string, p pickRow) ui.Element {
	return ui.ButtonBase().Key(key).Style(style.Height(menuRow), style.Padding(0, menuPad, 0, menuPad), style.Radius(radiusPick), style.FontSize(sizeUI), style.TextColor(s.a.look.text), style.Disabled(style.Opacity(alphaMuted)), rowGround).FocusRing(false).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(gapLoose), style.Align(style.Center)).Children(func() {
				ui.Icon(p.icon).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true), style.TextColor(s.a.look.text2))
				ui.Text(p.label).Style(style.SingleLine(true), style.MinWidth(0), style.MaxWidth(placeName))
				if p.note != "" {
					ui.Text(p.note).Style(style.FontSize(sizeCaption), style.TextColor(s.a.look.muted), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).TruncateMiddle()
				} else {
					ui.Spacer()
				}
				if p.picked {
					ui.Icon(iconCheck).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true), style.TextColor(s.a.look.text2))
				}
			})
		})
}

// pickPlace makes the conversation work in dir, and closes the panel.
func (s *spaceState) pickPlace(dir string) {
	s.pickOpen.Set(false)
	s.workIn(s.a.convs.current(), dir)
}

// folderIn is the bound folder of a Workspace that holds dir, written in
// full: the deepest, when several do. It is false when none does.
func (s *spaceState) folderIn(w contract.WorkspaceInfo, dir string) (string, bool) {
	root := ""
	for _, f := range w.Folders {
		folder := s.expand(f.Path)
		if rel, err := filepath.Rel(folder, dir); err == nil && filepath.IsLocal(rel) && len(folder) > len(root) {
			root = folder
		}
	}
	return root, root != ""
}
