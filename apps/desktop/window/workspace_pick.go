package window

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the panel that picks where a conversation works, in points: its
// width, the tallest its rows get before they scroll, how many plain folders it
// lists, how wide a row's name is before its path, and the room between it and
// its button.
const (
	placeWidth     = 340
	placeTall      = 480
	placeRecent    = 5
	placeNameWidth = 150
	placeGap       = 4
)

// pickRow is one row of the panel: a named Workspace or a plain folder, by the
// directory a conversation in it works in.
type pickRow struct {
	dir, label, note string
	icon             symbol
	// picked says it is the place in use, which has a check mark.
	picked bool
}

// placeTip says what the button that names a conversation's place is of.
const placeTip = "Where this conversation works"

// tellPlace gives b, the button that names a conversation's place, its tip: what
// it is of, or the whole name while it is cut.
func tellPlace(b ui.Element, name func() string) {
	cut := b.Truncated()
	b.Tooltip(func() string {
		if cut.Get() {
			return name()
		}
		return placeTip
	})
}

// placeButton builds the button that names where a new conversation works:
// the icon and the name of the Workspace, or the folder, cut where the room
// ends, and the panel that picks another.
func (s *spaceState) placeButton() {
	b := ui.ButtonBase().Key("workspace").
		Style(style.Height(controlHeight), style.MaxWidth(style.Fill), style.Padding(0, padControl, 0, padControl), style.Radius(radiusControl), style.FontSize(sizeCaption), style.TextColor(colors.muted),
			style.When(s.pickOpen, style.Background(colors.fill)), ground)
	b.Children(func() {
		ui.Row().Style(style.Gap(gapTight)).Children(func() {
			ui.DynamicOn(func() symbol { return s.places().icon(s.a.here()) }, func(mark symbol) {
				mark.draw(iconSize)
			})
			ui.Text(s.a.folder).Style(style.SingleLine(true), style.MinWidth(0))
		})
	})
	tellPlace(b, s.a.folder)
	s.placePanel(b, ui.SideTop)
}

// placePanel opens the panel that picks where the conversation works at a
// side of its button b, by a click on it.
func (s *spaceState) placePanel(b ui.Element, side ui.Side) {
	closeWithButton(s.pickOpen)
	b.OnClick(func() { s.pickOpen.Set(!s.pickOpen.Peek()) })
	s.a.popups.popover(b, s.pickOpen, func(panel ui.Element) {
		floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Width(placeWidth), panelMotion).FocusGroup(ui.Vertical)
		offer := ui.NewMemoFunc(func() placeOffer {
			picked := s.a.here()
			spaces, folders := s.offered(picked)
			visitID := ""
			if w, ok := s.places().byDir(picked); ok {
				visitID = w.ID
			}
			return placeOffer{picked: picked, visitWorkspaceID: visitID, spaces: spaces, folders: folders}
		}, samePlaceOffer)
		focusedOnce := false
		scrolling(placeTall, func() {
			ui.Dynamic(func() {
				cur := offer.Get()
				cur.focus = !focusedOnce
				focusedOnce = true
				s.placeRows(cur)
			})
		}).Style(style.Padding(panelPad))
	}, ui.Placement{Side: side, Align: style.Start, Offset: placeGap})
}

type placeOffer struct {
	picked           string
	visitWorkspaceID string
	spaces           []pickRow
	folders          []pickRow
	focus            bool
}

func samePlaceOffer(a, b placeOffer) bool {
	return a.picked == b.picked && a.visitWorkspaceID == b.visitWorkspaceID && slices.Equal(a.spaces, b.spaces) && slices.Equal(a.folders, b.folders)
}

// currentMark follows the Workspace of the open conversation, if any.
func (s *spaceState) currentMark() symbol {
	if w, ok := s.places().byDir(s.a.here()); ok {
		return s.marks.forID(w.ID)
	}
	return symbol{}
}

// offered are the rows of the panel, with picked the place in use: the named
// Workspaces, and the last plain folders that conversations worked in, with the
// folder picked before them when it is not one of them, and no folder after them.
func (s *spaceState) offered(picked string) (spaces, folders []pickRow) {
	for _, w := range s.list.Get().Workspaces {
		spaces = append(spaces, pickRow{dir: w.Dir, label: w.Name, icon: s.marks.forID(w.ID)})
	}
	dirs := []string{}
	for _, info := range s.a.convs.sessions.Get() {
		dir := info.Workspace
		if _, named := s.places().byDir(dir); dir != "" && !named && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	dirs = dirs[:min(len(dirs), placeRecent)]
	if _, named := s.places().byDir(picked); !named && picked != "" && !slices.Contains(dirs, picked) {
		dirs = append([]string{picked}, dirs...)
	}
	for _, dir := range dirs {
		folders = append(folders, pickRow{dir: dir, label: s.places().folder(dir), note: s.a.short(dir), icon: mono(iconFolder)})
	}
	return spaces, append(folders, pickRow{label: noFolder, icon: mono(iconNoFolder)})
}

// placeRows builds the rows of the panel: the Workspaces and the folders, the
// two ways to make a choice of one's own, and the way to the place in use,
// each group under some room. The row of the place in use takes the focus as the
// panel opens. No place is offered while a Run goes, which keeps its folder.
func (s *spaceState) placeRows(cur placeOffer) {
	picked, spaces, folders := cur.picked, cur.spaces, cur.folders
	ui.Show(s.a.convs.running, func() {
		ui.Text("The folder can change once the task ends.").Style(style.FontSize(sizeCaption), style.TextColor(colors.muted), style.Padding(gapTight, menuPad))
	})
	all := append(slices.Clone(spaces), folders...)
	focus := slices.IndexFunc(all, func(p pickRow) bool { return p.dir == picked })
	for i, p := range all {
		if i == len(spaces) && i > 0 {
			panelRoom()
		}
		p.picked = p.dir == picked
		row := placeRow("place-"+p.dir, p)
		if cur.focus && i == max(focus, 0) {
			row.AutoFocus()
		}
		row.Disabled(s.a.convs.running).OnClick(func() { s.pickPlace(p.dir) })
	}
	panelRoom()
	s.placeActions()
	s.placeVisit(cur)
}

// placeActions builds the two ways to choose a place of one's own: a folder,
// with the system's dialog, and a new Workspace.
func (s *spaceState) placeActions() {
	if s.a.cfg.PickFolder != nil {
		placeRow("choose-folder", pickRow{label: "Choose folder…", icon: mono(iconFolder)}).Disabled(s.a.convs.running).OnClick(func() {
			s.pickOpen.Set(false)
			s.pickFolder()
		})
	}
	placeRow("new-workspace", pickRow{label: "New Workspace…", icon: mono(iconWorkspace)}).Disabled(s.a.convs.running).OnClick(func() {
		s.pickOpen.Set(false)
		s.openNew()
	})
}

// placeVisit builds the way to the place in use: the view of a Workspace, or
// a folder in Finder. No folder has none.
func (s *spaceState) placeVisit(cur placeOffer) {
	row := pickRow{label: revealLabel, icon: mono(iconLaunch)}
	// [SECURITY] opening a folder that is an app would run it, so the folder is shown and not opened.
	visit := s.a.opener.reveal
	if cur.visitWorkspaceID != "" {
		id := cur.visitWorkspaceID
		row, visit = pickRow{label: "Open Workspace", icon: s.marks.forID(id)}, func(string) { s.open(id) }
	}
	if cur.picked == "" || visit == nil {
		return
	}
	panelRoom()
	placeRow("visit", row).OnClick(func() {
		s.pickOpen.Set(false)
		visit(cur.picked)
	})
}

// placeRow builds one row of the panel: an icon, a name, the path in the
// muted color when the place has one, and a check mark at the end while it
// is the place in use.
func placeRow(key string, p pickRow) ui.Element {
	return menuRowOf(key, func() {
		p.icon.draw(iconSize).Style(style.TextColor(colors.text2))
		ui.Text(p.label).Style(style.SingleLine(true), style.MinWidth(0), style.MaxWidth(placeNameWidth))
		if p.note != "" {
			ui.Text(p.note).Style(style.FontSize(sizeCaption), style.TextColor(colors.muted), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).TruncateMiddle()
		} else {
			ui.Spacer()
		}
		if p.picked {
			iconIn(iconCheck, colors.text2, iconSize)
		}
	}).Style(style.Disabled(style.Opacity(alphaMuted)))
}

// pickPlace makes the conversation work in dir, and closes the panel.
func (s *spaceState) pickPlace(dir string) {
	s.pickOpen.Set(false)
	s.workIn(s.a.convs.currentPeek(), dir)
}

// folderIn is the bound folder of a Workspace that holds dir, written in full:
// the deepest, when several do. It is false when none does.
func (s *spaceState) folderIn(w contract.WorkspaceInfo, dir string) (string, bool) {
	_, root := s.boundOver(w, dir)
	return root, root != ""
}

// boundOver is the bound folder of a Workspace that holds dir, and its path in
// full: its real one or the one the person wrote, whichever dir lies under.
func (s *spaceState) boundOver(w contract.WorkspaceInfo, dir string) (over contract.WorkspaceFolder, root string) {
	for _, f := range w.Folders {
		for _, path := range []string{f.Dir, s.expand(f.Path)} {
			if rel, err := filepath.Rel(path, dir); err == nil && filepath.IsLocal(rel) && len(path) > len(root) {
				over, root = f, path
			}
		}
	}
	return over, root
}
