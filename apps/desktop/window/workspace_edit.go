package window

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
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
func (s *spaceState) failLine(part string) {
	ui.Show(func() bool { return s.edit.failedAt(part) != "" }, func() {
		ui.Text(func() string { return sentence(s.edit.failedAt(part)) }).Style(style.FontSize(sizeUI), style.TextColor(s.a.look.bad))
	})
}

// deleteSection builds the way to delete the Workspace: a quiet button, and
// in its place, once clicked, what a delete leaves and the two buttons that
// answer it.
func (s *spaceState) deleteSection(id string) {
	e := &s.edit
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Show(e.confirm, func() {
			ui.Row().Style(style.Gap(gapLoose), style.Align(style.Center), style.Margin(0, 0, 0, -padControl)).Children(func() {
				ui.Text("Delete this Workspace? Its folders and conversations stay.").Style(style.FontSize(sizeUI), style.TextColor(s.a.look.text2), style.Padding(0, 0, 0, padControl))
				s.a.textButton("delete-yes", "Delete", nil, nil).Style(style.TextColor(s.a.look.bad)).OnClick(func() { s.delete(id) })
				s.a.textButton("delete-no", "Cancel", nil, nil).OnClick(func() { e.confirm.Set(false) })
			})
		}, func() {
			ui.Row().Style(style.Margin(0, 0, 0, -padControl)).Children(func() {
				s.a.textButton("delete", "Delete Workspace", nil, nil).Style(style.TextColor(s.a.look.muted)).OnClick(func() { e.confirm.Set(true) })
			})
		})
		s.failLine(partDelete)
	})
}

// delete ends the Workspace and closes its view. Its folders and its
// conversations stay.
func (s *spaceState) delete(id string) {
	if s.a.daemon.Backend == nil {
		return
	}
	s.edit.failed.Set(spaceFail{})
	tell(s.a.daemon, func(ctx context.Context) error {
		return s.a.daemon.RemoveWorkspace(ctx, id)
	}, func(err error) {
		if err != nil {
			s.edit.failed.Set(spaceFail{partDelete, reasonOf(err)})
			return
		}
		s.close()
		s.drop(id)
		s.reload()
		s.a.reloadSessions()
	})
}

// newBody builds the view of a Workspace that is yet to be made: its
// name, empty, the folders it will bind, and Create. Nothing is written
// until Create.
func (s *spaceState) newBody() {
	e := &s.edit
	blank := func() bool { return strings.TrimSpace(e.name.Get()) == "" }
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Row().Style(style.Gap(gapLoose), style.Align(style.Start)).Children(func() {
			s.nameField(func(string) { s.create() }, s.close, func(string) {}).Style(style.Grow(1))
			s.closeButton().OnClick(s.close)
		})
	})
	s.foldersSection(s.draftSource())
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Row().Children(func() {
			s.a.solid(s.a.textButton("create", "Create", nil, nil)).Disabled(blank).OnClick(s.create)
		})
		s.failLine(partCreate)
	})
}

// create makes the Workspace the draft describes, shows its view, and
// makes it the place the conversation works in, or the next one when none is
// open.
func (s *spaceState) create() {
	e := &s.edit
	name := strings.TrimSpace(e.name.Peek())
	if name == "" || s.making || s.a.daemon.Backend == nil {
		return
	}
	s.making = true
	e.failed.Set(spaceFail{})
	body, cv := contract.NewWorkspace{Name: name, Folders: slices.Clone(e.folders.Peek())}, s.a.convs.current()
	ask(s.a.daemon, func(ctx context.Context) (contract.WorkspaceInfo, error) {
		return s.a.daemon.NewWorkspace(ctx, body)
	}, func(w contract.WorkspaceInfo, err error) {
		s.making = false
		if err != nil {
			e.failed.Set(spaceFail{partCreate, reasonOf(err)})
			return
		}
		s.replace(w)
		s.workIn(cv, w.Dir)
		s.open(w.ID)
	})
}
