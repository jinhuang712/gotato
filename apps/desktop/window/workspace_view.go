package window

import (
	"path/filepath"
	"reflect"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// keys takes the key of the Workspace view: Escape closes it.
func (s *spaceState) keys() {
	ui.Show(s.shows, func() {
		s.a.prefs.keys["escape"].bind(s.close)
	})
}

// view builds the Workspace view in the conversation's place, made
// anew as it shows another Workspace.
func (s *spaceState) view() {
	ui.DynamicOn(s.page.Get, func(p *spacePage) {
		pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(columnWidth), style.Margin(0, style.AutoMargin),
				style.Padding(gapLoose, inspectionPad, inspectionPad, inspectionPad), style.Gap(inspectionGap)).Children(func() {
				if p.id == "" {
					s.newBody(p)
					return
				}
				s.body(p)
			})
		})
	})
}

// body builds the view of a Workspace that exists: its name, its
// folders, its rules and its skills, and the way to delete it.
func (s *spaceState) body(p *spacePage) {
	info := ui.NewMemoFunc(func() contract.WorkspaceInfo {
		w, _ := s.byID(p.id)
		return w
	}, func(x, y contract.WorkspaceInfo) bool { return reflect.DeepEqual(x, y) })
	s.top(p, info)
	s.foldersSection(p, s.folderSource(p, info))
	s.rulesSection(p.id, info)
	s.skillsSection(p, info)
	s.deleteSection(p)
}

// top builds the head of the view: the name and the close button, what
// could not be read, and the button that starts a conversation here.
func (s *spaceState) top(p *spacePage, info *ui.Memo[contract.WorkspaceInfo]) {
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Row().Style(style.Gap(gapLoose), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(gapTight)).Children(func() {
				ui.Show(p.naming, func() { s.renameField(p) }, func() { p.nameButton(info) })
				s.failLine(p.renaming)
			})
			s.closeButton().OnClick(s.close)
		})
		ui.Dynamic(func() {
			for _, p := range info.Get().Problems {
				ui.Text(sentence(p)).Style(style.FontSize(sizeUI), style.TextColor(s.a.look.warn))
			}
		})
		ui.Row().Style(style.Margin(gapTight, 0, 0, -padControl)).Children(func() {
			s.a.textButton("new-here", "New conversation", iconCompose, nil).OnClick(func() {
				s.a.startNewIn(info.Peek().Dir)
			})
		})
	})
}

// closeButton builds the button that closes the view, centered on the
// name.
func (s *spaceState) closeButton() ui.Element {
	return s.a.iconButton("close-workspace", iconClose, "Close").Style(style.Margin((spaceNameHeight-controlHeight)/2, 0, 0, 0))
}

// skillsSection builds the skills of the Workspace and of its folders, as
// the Skills page of Settings draws them, without the global ones. Each says
// where it comes from by a name the person knows, and by no path.
func (s *spaceState) skillsSection(p *spacePage, info *ui.Memo[contract.WorkspaceInfo]) {
	s.a.section("Skills", func() {
		ui.Dynamic(func() {
			skills := p.skills.Get()
			if len(skills) == 0 {
				s.a.hint("No skills yet. Ask for one in a conversation here.")
				return
			}
			// Room parts the rows, with no line between them.
			ui.Column().Key("skills").Children(func() {
				for _, sk := range skills {
					s.a.spaceSkillRow(sk, s.skillHome(sk, info.Get()))
				}
			})
		})
	})
}

// skillHome names where a skill of a Workspace comes from: the bound folder
// that holds it, or the Workspace itself.
func (s *spaceState) skillHome(sk contract.SkillInfo, w contract.WorkspaceInfo) string {
	if folder, ok := s.folderIn(w, filepath.Dir(sk.Path)); ok && sk.Layer != layerWorkspace {
		return filepath.Base(folder)
	}
	return "Workspace"
}
