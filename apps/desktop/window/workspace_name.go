package window

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceNameHeight is the height of the Workspace's name in the view, a
// button or the field it turns into.
const spaceNameHeight = 34

// spaceName builds the Workspace's name in the size of a page's title. A
// click turns it into a field.
func (a *App) spaceName(info *ui.Memo[contract.WorkspaceInfo]) {
	ui.ButtonBase().Key("name").Tooltip("Rename").
		Style(s.Height(spaceNameHeight), s.Padding(0, padControl, 0, padControl), s.Margin(0, 0, 0, -padControl), s.Radius(radiusControl), s.Align(s.Center), s.AlignSelf(s.Start), s.MaxWidth(s.Fill), ground).
		Children(func() {
			ui.Text(func() string { return info.Get().Name }).Style(s.FontSize(pageTitle), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true), s.MinWidth(0))
		}).
		OnClick(func() { a.startSpaceRename(info.Peek()) })
}

// startSpaceRename turns the name into a field that holds it.
func (a *App) startSpaceRename(w contract.WorkspaceInfo) {
	e := &a.spaces.edit
	e.failed.Set(spaceFail{})
	e.name.Set(w.Name)
	e.fresh = true
	e.naming.Set(true)
}

// nameField builds the field a Workspace's name is typed in, in the size of
// the name: Enter and Escape are given to enter and escape, and leaving the
// field to leave. It takes the focus as it shows.
func (a *App) nameField(enter func(text string), escape func(), leave func(text string)) *ui.TextInputElement {
	e := &a.spaces.edit
	field := ui.TextInputBase(e.name).Placeholder("Name")
	field.OnTextKey(func(k ui.TextKey) bool {
		switch {
		case k.Key == ui.KeyEnter && k.Mods == 0:
			enter(k.Text())
		case a.keys["escape"].matches(k.Key, k.Mods):
			escape()
		default:
			return false
		}
		return true
	})
	field.Key("name-field").Label("Name").
		Style(s.FontSize(pageTitle), s.FontWeight(s.Weight(weightMedium)), s.Height(spaceNameHeight), s.Padding(0, padControl, 0, padControl), s.Margin(0, 0, 0, -padControl),
			s.Radius(radiusControl), s.Background(a.look.fill), s.PlaceholderColor(a.look.muted), s.MinWidth(0)).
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

// renameSpaceField builds the name of a Workspace as a field: Enter or leaving
// it keeps the name, Escape takes the edit back.
func (a *App) renameSpaceField(id string) {
	e := &a.spaces.edit
	keep := func(text string) {
		if e.naming.Peek() {
			a.keepSpaceName(id, text)
		}
	}
	a.nameField(keep, func() { e.naming.Set(false) }, keep)
}

// keepSpaceName ends the edit of the name and sends it to the Daemon, unless
// it is blank or the same.
func (a *App) keepSpaceName(id, text string) {
	name := strings.TrimSpace(text)
	a.spaces.edit.naming.Set(false)
	w, ok := a.spaceByID(id)
	if !ok || name == "" || name == w.Name {
		return
	}
	a.changeSpace(id, contract.ChangeWorkspace{Name: &name}, partName)
}

// expand writes a path of a Workspace's folder in full: "~/" is the home
// folder.
func (a *App) expand(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(a.cfg.Home, rest)
	}
	return path
}
