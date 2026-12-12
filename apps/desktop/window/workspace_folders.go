package window

import (
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// folderSource is where the folders of the view come from and go to: the
// Daemon for a Workspace that exists, the draft for one that is yet to be
// made.
type folderSource struct {
	// list is the folders as they stand, which a binding follows.
	list func() []contract.WorkspaceFolder
	// set replaces the list of folders by these paths.
	set func(paths []string)
}

// paths are the paths of the folders as written.
func paths(folders []contract.WorkspaceFolder) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f.Path
	}
	return out
}

// folderSource is the source of the folders of the Workspace id.
func (a *App) folderSource(id string, info *ui.Memo[contract.WorkspaceInfo]) folderSource {
	return folderSource{
		list: func() []contract.WorkspaceFolder { return info.Get().Folders },
		set: func(list []string) {
			a.changeSpace(id, contract.ChangeWorkspace{Folders: &list}, partFolders)
		},
	}
}

// draftSource is the source of the folders of a Workspace not yet made.
func (a *App) draftSource() folderSource {
	e := &a.spaces.edit
	return folderSource{
		list: func() []contract.WorkspaceFolder {
			var out []contract.WorkspaceFolder
			for _, p := range e.folders.Get() {
				out = append(out, contract.WorkspaceFolder{Path: p})
			}
			return out
		},
		set: func(list []string) { e.folders.Set(list) },
	}
}

// foldersSection builds the folders a Workspace binds, and under them the
// button that adds one.
func (a *App) foldersSection(src folderSource) {
	a.section("Folders", func() {
		ui.Column().Style(s.Gap(gapTight)).Children(func() {
			ui.Dynamic(func() {
				folders := src.list()
				if len(folders) == 0 {
					a.hint("No folders yet. Add the ones this work is in.")
					return
				}
				for _, f := range folders {
					a.folderRow(f, src)
				}
			})
			a.failLine(partFolders)
			if a.cfg.PickFolder != nil {
				a.addFolderButton(src)
			}
		})
	})
}

// addFolderButton builds the button that adds a folder under the folders: a
// plus in the icon column of their rows, so its label stands under their
// names. Its ground reaches padControl left of the column, as a text button's.
func (a *App) addFolderButton(src folderSource) {
	ui.ButtonBase().Key("add-folder").Label("Add folder").
		Style(s.Height(controlHeight), s.Padding(0, padControl, 0, padControl), s.Margin(0, 0, 0, -padControl), s.Radius(radiusControl), s.TextColor(a.look.text2), s.FontSize(sizeUI), s.Align(s.Center), s.Justify(s.Start), s.AlignSelf(s.Start), s.Gap(gapLoose), ground).
		OnClick(func() { a.addFolder(src) }).
		Children(func() {
			ui.Icon(iconPlus).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
			ui.Text("Add folder…").Style(s.SingleLine(true))
		})
}

// folderRow builds one folder: its icon, its name and its path, and, under
// the pointer or the keyboard, what the person can do with it, in whose place
// a missing folder says so until then.
func (a *App) folderRow(f contract.WorkspaceFolder, src folderSource) {
	full := a.expand(f.Path)
	ui.Row().Key("folder-"+f.Path).Group().Style(s.MinHeight(cardRow+gapLoose), s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		ink := a.look.text
		if f.Missing {
			ink = a.look.text2
		}
		ui.Icon(iconFolder).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(ink))
		ui.Text(filepath.Base(full)).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true), s.MaxWidth(spaceFolderName))
		ui.Text(a.short(full)).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		a.folderActions(f, full, src)
		if f.Missing {
			ui.Row().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Align(s.Center), s.GroupHover(s.Opacity(0)), s.GroupFocusWithin(s.Opacity(0))).Children(func() {
				ui.Text("Not available").Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
			})
		}
	})
}

// spaceFolderName is the widest a folder's name is in the view.
const spaceFolderName = 220

// folderActions builds what a folder offers, drawn only while the pointer or
// the keyboard is on its row: show it in Finder, unless it is missing, and
// take it off the list, which leaves the folder itself alone.
func (a *App) folderActions(f contract.WorkspaceFolder, full string, src folderSource) {
	var actions []rowAction
	if !f.Missing {
		actions = a.revealAction(full)
	}
	actions = append(actions, rowAction{"Remove", func() {
		rest := slices.DeleteFunc(paths(src.list()), func(p string) bool { return p == f.Path })
		src.set(rest)
	}})
	a.hoverActions("folder-"+f.Path, actions)
}

// addFolder asks the person for a folder with the system's dialog and adds it
// to the list, unless it is there.
func (a *App) addFolder(src folderSource) {
	if a.cfg.PickFolder == nil {
		return
	}
	from := a.cfg.Home
	if list := src.list(); len(list) > 0 {
		from = a.expand(list[len(list)-1].Path)
	}
	go func() {
		dir, ok := a.cfg.PickFolder(from)
		if !ok {
			return
		}
		a.cfg.Post(func() {
			now := paths(src.list())
			if !slices.Contains(now, dir) {
				src.set(append(now, dir))
			}
		})
	}()
}
