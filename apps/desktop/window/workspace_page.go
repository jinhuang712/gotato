package window

import (
	"context"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spacePage is one opening of the Workspace view, of a named Workspace or of
// one that is yet to be made, with what the person does in it. The next opening
// starts with a page of its own, so an answer knows the page that asked.
type spacePage struct {
	// id is the ID of the Workspace, and "" for one that is yet to be made.
	id string
	// skills are the skills of the Workspace and of its folders.
	skills *ui.Signal[[]contract.SkillInfo]
	// naming says the name shows as a field, name is what the field holds, and
	// selectName that the field selects it all as it takes the focus.
	naming     *ui.Signal[bool]
	name       *ui.Signal[string]
	selectName bool
	// folders are those of a Workspace that is yet to be made, and making says
	// the Daemon was asked to make it.
	folders *ui.Signal[[]string]
	making  bool
	// confirm says Delete waits for its second step.
	confirm *ui.Signal[bool]
	// renaming, binding, deleting and creating are the parts of the page that
	// a refusal is said beside.
	renaming, binding, deleting, creating *form
}

// newPage returns a page of the Workspace id on which nothing was done.
func (s *spaceState) newPage(id string) *spacePage {
	p := &spacePage{
		id: id, naming: ui.NewSignal(false), name: ui.NewSignal(""), confirm: ui.NewSignal(false),
		skills:  ui.NewSignalFunc([]contract.SkillInfo(nil), slices.Equal[[]contract.SkillInfo]),
		folders: ui.NewSignalFunc([]string(nil), slices.Equal[[]string]),
	}
	for _, part := range []**form{&p.renaming, &p.binding, &p.deleting, &p.creating} {
		*part = s.a.formWhile(func() bool { return s.page.Peek() == p })
		(*part).says = reasonAlone
	}
	return p
}

// reasonAlone is why something failed, for a line beside what was asked for.
func reasonAlone(_ string, err error) string { return sentence(reasonOf(err)) }

// shows says the Workspace view shows. A binding that calls it
// follows the choice.
func (s *spaceState) shows() bool { return s.page.Get() != nil }

// show opens p with nothing else showing in the conversation's place.
func (s *spaceState) show(p *spacePage) {
	s.a.panes.showOnly(paneWorkspace)
	s.page.Set(p)
}

// open shows the view of the named Workspace id in the place of the
// conversation.
func (s *spaceState) open(id string) *spacePage {
	p := s.newPage(id)
	s.show(p)
	s.loadSkills(p)
	s.a.rules.refreshRules()
	return p
}

// openNew shows the view of a Workspace that is yet to be made,
// with the folder the conversation works in, unless that is the home folder or
// another Workspace.
func (s *spaceState) openNew() *spacePage {
	p := s.newPage("")
	dir := s.a.workspaceOf(s.a.convs.current())
	if _, named := s.byDir(dir); dir != "" && dir != s.a.cfg.Home && !named {
		p.folders.Set([]string{dir})
	}
	s.show(p)
	return p
}

// close closes the Workspace view.
func (s *spaceState) close() { s.page.Set(nil) }

// loadSkills asks for the skills of the Workspace of p and of its folders,
// without the global ones.
func (s *spaceState) loadSkills(p *spacePage) {
	w, ok := s.byID(p.id)
	if !ok {
		return
	}
	fetch(s.a.daemon, func(daemon Backend, ctx context.Context) (contract.Catalog, error) {
		return daemon.Catalog(ctx, w.Dir)
	}, func(catalog contract.Catalog, err error) {
		// [LIMITATION] skills that could not be read stay away: the view is asked for them again as it opens.
		if err == nil {
			p.skills.Set(slices.DeleteFunc(slices.Clone(catalog.Skills), func(sk contract.SkillInfo) bool { return sk.Layer == layerGlobal }))
		}
	})
}

// failLine builds the reason the Daemon gave for refusing a change made in a
// part of the page, while it stands.
func (s *spaceState) failLine(part *form) {
	ui.Show(func() bool { return part.problem.Get() != "" }, func() {
		ui.Text(part.problem).Style(style.FontSize(sizeUI), style.TextColor(s.a.look.bad))
	})
}
