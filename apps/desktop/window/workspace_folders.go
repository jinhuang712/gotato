package window

import (
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// folderSource is where the folders of the view come from and go to: the
// Daemon for a Workspace that exists, the draft for one that is yet to be
// made.
type folderSource struct {
	// list is the folders as they stand, which a binding follows.
	list func() []contract.WorkspaceFolder
	// add and remove change the list by one folder, which goes by its path.
	add, remove func(path string)
}

// folderSource is the source of the folders of the Workspace of p.
func (s *spaceState) folderSource(p *spacePage, info *ui.Memo[contract.WorkspaceInfo]) folderSource {
	change := func(to contract.ChangeWorkspace) { s.change(p.id, to, p.binding, "The folders could not be changed") }
	return folderSource{
		list:   func() []contract.WorkspaceFolder { return info.Get().Folders },
		add:    func(path string) { change(contract.ChangeWorkspace{AddFolder: path}) },
		remove: func(path string) { change(contract.ChangeWorkspace{RemoveFolder: path}) },
	}
}

// draftSource is the source of the folders of a Workspace not yet made.
func draftSource(p *spacePage) folderSource {
	return folderSource{
		list: func() []contract.WorkspaceFolder {
			var out []contract.WorkspaceFolder
			for _, p := range p.folders.Get() {
				out = append(out, contract.WorkspaceFolder{Path: p})
			}
			return out
		},
		add: func(path string) { p.folders.Set(append(slices.Clone(p.folders.Peek()), path)) },
		remove: func(path string) {
			p.folders.Set(slices.DeleteFunc(slices.Clone(p.folders.Peek()), func(p string) bool { return p == path }))
		},
	}
}

// foldersSection builds the folders a Workspace binds, and under them the
// button that adds one.
func (s *spaceState) foldersSection(p *spacePage, src folderSource) {
	section("Folders", func() {
		ui.Column().Style(style.Gap(gapTight)).Children(func() {
			ui.Dynamic(func() {
				folders := src.list()
				if len(folders) == 0 {
					hint("No folders yet. Add the ones this work is in.")
					return
				}
				for _, f := range folders {
					s.folderRow(f, src)
				}
			})
			failLine(p.binding)
			if s.a.cfg.PickFolder != nil {
				s.addFolderButton(src)
			}
		})
	})
}

// addFolderButton builds the button that adds a folder under the folders: a
// plus in the icon column of their rows, so its label stands under their
// names. Its ground reaches padControl left of the column, as a text button's.
func (s *spaceState) addFolderButton(src folderSource) {
	ui.ButtonBase().Key("add-folder").Label("Add folder").
		Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.Margin(0, 0, 0, -padControl), style.Radius(radiusControl), ground,
			style.TextColor(colors.text2), style.FontSize(sizeUI), style.Align(style.Center), style.Justify(style.Start), style.AlignSelf(style.Start), style.Gap(gapLoose)).
		OnClick(func() { s.addFolder(src) }).
		Children(func() {
			ui.Icon(iconPlus).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
			ui.Text("Add folder…").Style(style.SingleLine(true))
		})
}

// folderRow builds one folder: its icon, its name and its path, and, under
// the pointer or the keyboard, what the person can do with it, in whose place
// a missing folder says so until then.
func (s *spaceState) folderRow(f contract.WorkspaceFolder, src folderSource) {
	full := s.expand(f.Path)
	ui.Row().Key("folder-"+f.Path).Group().Style(style.MinHeight(cardRow+gapLoose), style.Gap(gapLoose), style.Align(style.Center)).Children(func() {
		ink := colors.text
		if f.Missing {
			ink = colors.text2
		}
		ui.Icon(iconFolder).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true), style.TextColor(ink))
		ui.Text(filepath.Base(full)).Style(style.FontSize(sizeUI), style.TextColor(ink), style.SingleLine(true), style.NoShrink(true), style.MaxWidth(spaceFolderName))
		ui.Text(s.a.short(full)).Style(style.FontSize(sizeCaption), style.TextColor(colors.muted), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).TruncateMiddle()
		s.folderActions(f, full, src)
		if f.Missing {
			ui.Row().Style(style.Position(style.Absolute), style.Right(0), style.Top(0), style.Bottom(0), style.Align(style.Center),
				style.GroupHover(style.Opacity(0)), style.GroupFocusWithin(style.Opacity(0))).Children(func() {
				ui.Text("Not available").Style(style.FontSize(sizeCaption), style.TextColor(colors.muted), style.SingleLine(true))
			})
		}
	})
}

// spaceFolderName is the widest a folder's name is in the view.
const spaceFolderName = 220

// folderActions builds what a folder offers, drawn only while the pointer or
// the keyboard is on its row: show it in Finder, unless it is missing, and
// take it off the list, which leaves the folder itself alone.
func (s *spaceState) folderActions(f contract.WorkspaceFolder, full string, src folderSource) {
	var actions []rowAction
	if !f.Missing {
		actions = s.a.opener.revealAction(full)
	}
	actions = append(actions, rowAction{"Remove", func() { src.remove(f.Path) }})
	hoverActions("folder-"+f.Path, actions)
}

// addFolder asks the person for a folder with the system's dialog and adds it
// to the list, unless it is there.
func (s *spaceState) addFolder(src folderSource) {
	from := s.a.cfg.Home
	if list := src.list(); len(list) > 0 {
		from = s.expand(list[len(list)-1].Path)
	}
	s.askFolder(from, func(dir string) {
		if !slices.ContainsFunc(src.list(), func(f contract.WorkspaceFolder) bool { return f.Path == dir }) {
			src.add(dir)
		}
	})
}

// askFolder asks the person for a folder with the system's dialog, which starts
// at from, and runs then with the one they choose. The buttons that lead here
// show only where there is such a dialog.
func (s *spaceState) askFolder(from string, then func(dir string)) {
	go func() {
		if dir, ok := s.a.cfg.PickFolder(from); ok {
			s.a.daemon.post(func() { then(dir) })
		}
	}()
}
