package window

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// deleteSection builds the way to delete the Workspace: a quiet button, and
// in its place, once clicked, what a delete leaves and the two buttons that
// answer it.
func (s *spaceState) deleteSection(p *spacePage) {
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Show(p.confirm, func() {
			ui.Row().Style(style.Gap(gapLoose), style.Align(style.Center), style.Margin(0, 0, 0, -padControl)).Children(func() {
				ui.Text("Delete this Workspace? Its folders and conversations stay.").Style(style.FontSize(sizeUI), style.TextColor(s.a.look.text2), style.Padding(0, 0, 0, padControl))
				s.a.textButton("delete-yes", "Delete", nil, nil).Style(style.TextColor(s.a.look.bad)).OnClick(func() { s.delete(p) })
				s.a.textButton("delete-no", "Cancel", nil, nil).OnClick(func() { p.confirm.Set(false) })
			})
		}, func() {
			ui.Row().Style(style.Margin(0, 0, 0, -padControl)).Children(func() {
				s.a.textButton("delete", "Delete Workspace", nil, nil).Style(style.TextColor(s.a.look.muted)).OnClick(func() { p.confirm.Set(true) })
			})
		})
		s.failLine(p.deleting)
	})
}

// delete ends the Workspace of p, whose view closes as it leaves the list. Its
// folders and its conversations stay.
func (s *spaceState) delete(p *spacePage) {
	p.deleting.asks()
	s.list.change(change[contract.WorkspaceList]{key: p.id, send: func(daemon Backend, ctx context.Context) error {
		return daemon.RemoveWorkspace(ctx, p.id)
	}}, func(err error) {
		if err != nil {
			p.deleting.refused("The Workspace could not be deleted", err)
			return
		}
		s.drop(p.id)
		s.a.convs.sessions.reload()
	})
}

// newBody builds the view of a Workspace that is yet to be made: its
// name, empty, the folders it will bind, and Create. Nothing is written
// until Create.
func (s *spaceState) newBody(p *spacePage) {
	blank := func() bool { return strings.TrimSpace(p.name.Get()) == "" }
	create := func() { s.create(p) }
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Row().Style(style.Gap(gapLoose), style.Align(style.Start)).Children(func() {
			s.nameField(p, func(string) { create() }, s.close, func(string) {}).Style(style.Grow(1))
			s.closeButton().OnClick(s.close)
		})
	})
	s.foldersSection(p, draftSource(p))
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Row().Children(func() {
			s.a.solid(s.a.textButton("create", "Create", nil, nil)).Disabled(blank).OnClick(create)
		})
		s.failLine(p.creating)
	})
}

// create makes the Workspace that p describes and makes it the place the
// conversation works in, or the next one when none is open. Its view takes the
// place of p, unless the person left p.
func (s *spaceState) create(p *spacePage) {
	name := strings.TrimSpace(p.name.Peek())
	if name == "" || p.making {
		return
	}
	p.making = true
	p.creating.asks()
	body, cv := contract.NewWorkspace{Name: name, Folders: slices.Clone(p.folders.Peek())}, s.a.convs.current()
	ask(s.a.daemon, func(daemon Backend, ctx context.Context) (contract.WorkspaceInfo, error) {
		return daemon.NewWorkspace(ctx, body)
	}, func(w contract.WorkspaceInfo, err error) {
		p.making = false
		if err != nil {
			p.creating.refused("The Workspace could not be made", err)
			return
		}
		s.replace(w)
		s.workIn(cv, w.Dir)
		if p.creating.shows() {
			s.open(w.ID)
		}
	})
}
