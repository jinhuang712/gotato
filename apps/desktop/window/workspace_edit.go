package window

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceFail is the last change of the view the Daemon refused, and the part
// of the view it was a change of, which says its reason beside it.
type spaceFail struct{ part, text string }

// The parts of the Workspace view a refusal is said beside.
const (
	partName    = "name"
	partFolders = "folders"
	partDelete  = "delete"
	partCreate  = "create"
)

// spaceEdit is what the person is doing in the view: the name they edit, the
// folders of a Workspace not yet made, whether Delete waits for its second
// step, and the last refusal. A view takes it as it opens.
type spaceEdit struct {
	naming  *ui.Signal[bool]
	name    *ui.Signal[string]
	fresh   bool
	folders *ui.Signal[[]string]
	confirm *ui.Signal[bool]
	failed  *ui.Signal[spaceFail]
}

// newSpaceEdit returns the state of a view with nothing in it.
func newSpaceEdit() spaceEdit {
	return spaceEdit{
		naming: ui.NewSignal(false), name: ui.NewSignal(""),
		folders: ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
		confirm: ui.NewSignal(false), failed: ui.NewSignal(spaceFail{}),
	}
}

// reset empties the state for a view that opens, with folders in the list of
// a Workspace not yet made.
func (e *spaceEdit) reset(folders []string) {
	e.naming.Set(false)
	e.name.Set("")
	e.fresh = false
	e.folders.Set(folders)
	e.confirm.Set(false)
	e.failed.Set(spaceFail{})
}

// failedAt is what the Daemon refused of part, or "".
func (e *spaceEdit) failedAt(part string) string {
	if f := e.failed.Get(); f.part == part {
		return f.text
	}
	return ""
}

// failLine builds the reason the Daemon gave for refusing a change of part,
// while it stands.
func (a *App) failLine(part string) {
	ui.Show(func() bool { return a.spaces.edit.failedAt(part) != "" }, func() {
		ui.Text(func() string { return sentence(a.spaces.edit.failedAt(part)) }).Style(s.FontSize(sizeUI), s.TextColor(a.look.bad))
	})
}

// deleteSection builds the way to delete the Workspace: a quiet button, and
// in its place, once clicked, what a delete leaves and the two buttons that
// answer it.
func (a *App) deleteSection(id string) {
	e := &a.spaces.edit
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		ui.Show(e.confirm, func() {
			ui.Row().Style(s.Gap(gapLoose), s.Align(s.Center), s.Margin(0, 0, 0, -padControl)).Children(func() {
				ui.Text("Delete this Workspace? Its folders and conversations stay.").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Padding(0, 0, 0, padControl))
				a.textButton("delete-yes", "Delete", nil, nil).Style(s.TextColor(a.look.bad)).OnClick(func() { a.deleteSpace(id) })
				a.textButton("delete-no", "Cancel", nil, nil).OnClick(func() { e.confirm.Set(false) })
			})
		}, func() {
			ui.Row().Style(s.Margin(0, 0, 0, -padControl)).Children(func() {
				a.textButton("delete", "Delete Workspace", nil, nil).Style(s.TextColor(a.look.muted)).OnClick(func() { e.confirm.Set(true) })
			})
		})
		a.failLine(partDelete)
	})
}

// deleteSpace ends the Workspace and closes its view. Its folders and its
// conversations stay.
func (a *App) deleteSpace(id string) {
	if a.cfg.Backend == nil {
		return
	}
	a.spaces.edit.failed.Set(spaceFail{})
	go func() {
		err := a.cfg.Backend.RemoveWorkspace(a.ctx, id)
		a.cfg.Post(func() {
			if err != nil {
				a.spaces.edit.failed.Set(spaceFail{partDelete, reasonOf(err)})
				return
			}
			a.closeWorkspace()
			a.dropSpace(id)
			a.reloadWorkspaces()
			a.reloadSessions()
		})
	}()
}

// newSpaceBody builds the view of a Workspace that is yet to be made: its
// name, empty, the folders it will bind, and Create. Nothing is written
// until Create.
func (a *App) newSpaceBody() {
	e := &a.spaces.edit
	blank := func() bool { return strings.TrimSpace(e.name.Get()) == "" }
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start)).Children(func() {
			a.nameField(func(string) { a.createSpace() }, a.closeWorkspace, func(string) {}).Style(s.Grow(1))
			a.closeSpaceButton().OnClick(a.closeWorkspace)
		})
	})
	a.foldersSection(a.draftSource())
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		ui.Row().Children(func() {
			a.solid(a.textButton("create", "Create", nil, nil)).Disabled(blank).OnClick(a.createSpace)
		})
		a.failLine(partCreate)
	})
}

// createSpace makes the Workspace the draft describes, shows its view, and
// makes it the place the conversation works in, or the next one when none is
// open.
func (a *App) createSpace() {
	e := &a.spaces.edit
	name := strings.TrimSpace(e.name.Peek())
	if name == "" || a.spaces.making || a.cfg.Backend == nil {
		return
	}
	a.spaces.making = true
	e.failed.Set(spaceFail{})
	body, cv := contract.NewWorkspace{Name: name, Folders: slices.Clone(e.folders.Peek())}, a.conv()
	go func() {
		w, err := a.cfg.Backend.NewWorkspace(a.ctx, body)
		a.cfg.Post(func() {
			a.spaces.making = false
			if err != nil {
				e.failed.Set(spaceFail{partCreate, reasonOf(err)})
				return
			}
			a.replaceSpace(w)
			a.workIn(cv, w.Dir)
			a.openWorkspace(w.ID)
		})
	}()
}
