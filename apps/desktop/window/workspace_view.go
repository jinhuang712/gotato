package window

import (
	"path/filepath"
	"reflect"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// view builds the view of a Workspace in the conversation's place.
func (s *spaceState) view(p *spacePage) {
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
// could not be read, each file by its name in the Workspace, and the button that
// starts a conversation here.
func (s *spaceState) top(p *spacePage, info *ui.Memo[contract.WorkspaceInfo]) {
	ui.Column().Style(style.Gap(gapTight)).Children(func() {
		ui.Row().Style(style.Gap(gapLoose), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(gapTight)).Children(func() {
				ui.Show(p.naming, func() { s.renameField(p) }, func() { p.nameButton(info) })
				failLine(p.renaming)
			})
			s.closeButton()
		})
		ui.Dynamic(func() {
			w := info.Get()
			for _, problem := range w.Problems {
				ui.Text(sentence(problemUnder(problem, w.Dir).String())).Style(style.FontSize(sizeUI), style.TextColor(colors.warn))
			}
		})
		ui.Row().Style(style.Margin(gapTight, 0, 0, -padControl)).Children(func() {
			textButton("new-here", "New conversation", iconCompose, nil).OnClick(func() {
				s.a.startNewIn(info.Peek().Dir)
			})
		})
	})
}

// closeButton builds the button that closes the view, centered on the
// name.
func (s *spaceState) closeButton() {
	iconButton("close-workspace", iconClose, "Close").Style(style.Margin((spaceNameHeight-controlHeight)/2, 0, 0, 0)).OnClick(s.a.panes.close)
}

// skillsSection builds the skills of the Workspace and of its folders, without
// the global ones. Each says where it comes from by a name the person knows,
// and by no path.
func (s *spaceState) skillsSection(p *spacePage, info *ui.Memo[contract.WorkspaceInfo]) {
	shown := ui.NewMemoFunc(p.skills.Get, slices.Equal[[]contract.SkillInfo])
	section("Skills", func() {
		ui.Dynamic(func() {
			skills := shown.Get()
			if len(skills) == 0 {
				hint("No skills yet. Ask for one in a conversation here.")
				return
			}
			// Room parts the rows, with no line between them.
			ui.Column().Key("skills").Children(func() {
				for _, sk := range skills {
					s.a.skillRow(sk, s.skillHome(sk, info.Get()))
				}
			})
		})
	})
}

// skillHome names where a skill of a Workspace comes from: the bound folder
// that holds it, or the Workspace itself.
func (s *spaceState) skillHome(sk contract.SkillInfo, w contract.WorkspaceInfo) string {
	if folder, root := s.boundOver(w, filepath.Dir(sk.Path)); root != "" && sk.Layer != contract.RuleScopeWorkspace {
		return filepath.Base(s.expand(folder.Path))
	}
	return "Workspace"
}

// skillRow builds one skill of a Workspace's view: its name, its description, from,
// which names where it comes from, and its actions, which, like a folder's, show
// under the pointer alone.
func (a *App) skillRow(sk contract.SkillInfo, from string) {
	settingRow(sk.Path, sk.Name, func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			value(sk.Description)
			ui.Row().Style(style.Gap(gapLoose)).Children(func() { label(from).Style(style.NoShrink(true)) })
		})
	}, func() { hoverActions(sk.Path, a.opener.fileActions(sk.Path)) })
}
