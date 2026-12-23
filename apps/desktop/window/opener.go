package window

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// opener is what the window does with a path: it opens one in the app that the
// system picks for it, or shows it in Finder. Either is nil where the window
// was given no way to do it, and then nothing offers it.
type opener struct {
	open, reveal func(path string)
	// thumbs says which files are pictures and documents, which are opened.
	thumbs *thumbs
	popups *popups
}

// opensRule reports whether the window opens the file at path as a rule's.
func (o *opener) opensRule(path string) bool {
	// [SECURITY] the path is read from the conversation, and opening a script or an app would run it, so only a file of Markdown is opened.
	if o.open == nil || !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".md") {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// opensLog reports whether the window opens the file at path as a task's log.
func (o *opener) opensLog(path string) bool {
	// [SECURITY] opening a script or an app would run it, so only a log is opened.
	return o.open != nil && strings.HasSuffix(path, ".log")
}

// opensFile reports whether a press on the file at path opens it, and does not
// show it in Finder.
func (o *opener) opensFile(path string) bool {
	// [SECURITY] opening a script or an app would run it, so only what the system shows is opened.
	return o.thumbs.pictured(handed{Path: path})
}

// openFile opens an image or a document, and shows any other file in Finder.
func (o *opener) openFile(path string) {
	do := o.reveal
	if o.opensFile(path) {
		do = o.open
	}
	if do != nil && path != "" {
		do(path)
	}
}

// fileItem offers in a menu what openFile does.
func (o *opener) fileItem(m *letterMenu, path string) {
	switch {
	case path == "":
	case !o.opensFile(path):
		o.revealItem(m, path)
	case o.open != nil:
		m.Item("Open", ui.KeyO).Icon(menuLaunch).OnClick(func() { o.open(path) })
	}
}

// revealLabel is what shows a file or a folder in Finder.
const revealLabel = "Reveal in Finder"

// revealItem offers in a menu to show the file at path in Finder.
func (o *opener) revealItem(m *letterMenu, path string) {
	if o.reveal != nil {
		m.Item(revealLabel, ui.KeyF).Icon(iconFolder).OnClick(func() { o.reveal(path) }).Disabled(path == "")
	}
}

// pathItems offers in a menu to copy a path and to show it in Finder.
func (o *opener) pathItems(m *letterMenu, c *ui.Context, path string) {
	m.Item("Copy path", ui.KeyC).Disabled(path == "").OnClick(func() { c.WriteClipboard(path) })
	o.revealItem(m, path)
}

// pathMenu gives a row of a file the menu of its path.
func (o *opener) pathMenu(row ui.Element, path string) {
	c := ui.Current()
	o.popups.contextMenu(row, func(m *letterMenu) { o.pathItems(m, c, path) })
}

// openAction, revealAction and fileActions are the buttons of a row that names
// a file: one that opens it, one that shows it in Finder, and both.
func (o *opener) openAction(label, path string) []rowAction {
	if o.open == nil || path == "" {
		return nil
	}
	return []rowAction{{label, func() { o.open(path) }}}
}

func (o *opener) revealAction(path string) []rowAction {
	if o.reveal == nil || path == "" {
		return nil
	}
	return []rowAction{{revealLabel, func() { o.reveal(path) }}}
}

func (o *opener) fileActions(path string) []rowAction {
	return append(o.openAction("Open", path), o.revealAction(path)...)
}
