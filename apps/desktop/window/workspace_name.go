package window

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceNameHeight is the height of the Workspace's name in the view, a
// button or the field it turns into.
const spaceNameHeight = 34

// name builds the Workspace's name in the size of a page's title. A
// click turns it into a field.
func (s *spaceState) name(info *ui.Memo[contract.WorkspaceInfo]) {
	ui.ButtonBase().Key("name").Tooltip("Rename").
		Style(style.Height(spaceNameHeight), style.Padding(0, padControl, 0, padControl), style.Margin(0, 0, 0, -padControl),
			style.Radius(radiusControl), style.Align(style.Center), style.AlignSelf(style.Start), style.MaxWidth(style.Fill), ground).
		Children(func() {
			ui.Text(func() string { return info.Get().Name }).Style(style.FontSize(pageTitleSize), style.FontWeight(style.Weight(weightMedium)), style.SingleLine(true), style.MinWidth(0))
		}).
		OnClick(func() { s.startRename(info.Peek()) })
}

// startRename turns the name into a field that holds it.
func (s *spaceState) startRename(w contract.WorkspaceInfo) {
	e := &s.edit
	e.failed.Set(spaceFail{})
	e.name.Set(w.Name)
	e.fresh = true
	e.naming.Set(true)
}

// nameField builds the field a Workspace's name is typed in, in the size of
// the name: Enter and Escape are given to enter and escape, and leaving the
// field to leave. It takes the focus as it shows.
func (s *spaceState) nameField(enter func(text string), escape func(), leave func(text string)) *ui.TextInputElement {
	e := &s.edit
	field := ui.TextInputBase(e.name).Placeholder("Name")
	field.OnTextKey(func(k ui.TextKey) bool {
		switch {
		case k.Key == ui.KeyEnter && k.Mods == 0:
			enter(k.Text())
		case s.a.prefs.keys["escape"].matches(k.Key, k.Mods):
			escape()
		default:
			return false
		}
		return true
	})
	field.Key("name-field").Label("Name").
		Style(style.FontSize(pageTitleSize), style.FontWeight(style.Weight(weightMedium)), style.Height(spaceNameHeight), style.Padding(0, padControl, 0, padControl),
			style.Margin(0, 0, 0, -padControl), style.Radius(radiusControl), style.Background(s.a.look.fill), style.PlaceholderColor(s.a.look.muted), style.MinWidth(0)).
		OnFocus(func(on bool) {
			if on && e.fresh {
				e.fresh = false
				field.SetTextSelection(0, len([]rune(e.name.Peek())))
			}
		}).
		OnFocusLeave(func() { leave(e.name.Peek()) }).
		AutoFocus()
	return field
}

// renameField builds the name of a Workspace as a field: Enter or leaving
// it keeps the name, Escape takes the edit back.
func (s *spaceState) renameField(id string) {
	e := &s.edit
	keep := func(text string) {
		if e.naming.Peek() {
			s.keepName(id, text)
		}
	}
	s.nameField(keep, func() { e.naming.Set(false) }, keep)
}

// keepName ends the edit of the name and sends it to the Daemon, unless
// it is blank or the same.
func (s *spaceState) keepName(id, text string) {
	name := strings.TrimSpace(text)
	s.edit.naming.Set(false)
	w, ok := s.byID(id)
	if !ok || name == "" || name == w.Name {
		return
	}
	s.change(id, contract.ChangeWorkspace{Name: &name}, partName)
}

// expand writes a path of a Workspace's folder in full: "~/" is the home
// folder.
func (s *spaceState) expand(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(s.a.cfg.Home, rest)
	}
	return path
}

// placeNameOf is the name of the named Workspace whose folder is dir, or of
// the folder, or noFolder for none.
func (s *spaceState) placeNameOf(dir string) string {
	if w, ok := s.byDir(dir); ok {
		return w.Name
	}
	return folderBase(dir, s.a.cfg.Home)
}

// placeIcon is the icon of a named Workspace when dir is one, of a folder, or
// of none when dir is "".
func (s *spaceState) placeIcon(dir string) *ui.SVG {
	if dir == "" {
		return iconNoFolder
	}
	if _, ok := s.byDir(dir); ok {
		return iconWorkspace
	}
	return iconFolder
}
