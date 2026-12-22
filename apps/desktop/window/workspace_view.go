package window

import (
	"path/filepath"
	"reflect"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// workspaceKeys takes the key of the Workspace view: Escape closes it.
func (a *App) workspaceKeys() {
	ui.Show(a.showsWorkspace, func() {
		a.keys["escape"].bind(a.closeWorkspace)
	})
}

// workspaceView builds the Workspace view in the conversation's place, made
// anew as it shows another Workspace.
func (a *App) workspaceView() {
	ui.DynamicOn(a.spaces.target.Get, func(t wsTarget) {
		pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(gapLoose, contextPad, contextPad, contextPad), s.Gap(contextGap)).Children(func() {
				if t.draft {
					a.newSpaceBody()
					return
				}
				a.spaceBody(t.id)
			})
		})
	})
}

// spaceBody builds the view of a Workspace that exists: its name, its
// folders, its rules and its skills, and the way to delete it.
func (a *App) spaceBody(id string) {
	info := ui.NewMemoFunc(func() contract.WorkspaceInfo {
		w, _ := a.spaceByID(id)
		return w
	}, func(x, y contract.WorkspaceInfo) bool { return reflect.DeepEqual(x, y) })
	a.spaceTop(id, info)
	a.foldersSection(a.folderSource(id, info))
	a.rulesSection(id, info)
	a.skillsSection(info)
	a.deleteSection(id)
}

// spaceTop builds the head of the view: the name and the close button, what
// could not be read, and the button that starts a conversation here.
func (a *App) spaceTop(id string, info *ui.Memo[contract.WorkspaceInfo]) {
	ui.Column().Style(s.Gap(gapTight)).Children(func() {
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(gapTight)).Children(func() {
				ui.Show(a.spaces.edit.naming, func() { a.renameSpaceField(id) }, func() { a.spaceName(info) })
				a.failLine(partName)
			})
			a.closeSpaceButton().OnClick(a.closeWorkspace)
		})
		ui.Dynamic(func() {
			for _, p := range info.Get().Problems {
				ui.Text(sentence(p)).Style(s.FontSize(sizeUI), s.TextColor(a.look.warn))
			}
		})
		ui.Row().Style(s.Margin(gapTight, 0, 0, -padControl)).Children(func() {
			a.textButton("new-here", "New conversation", iconCompose, nil).OnClick(func() {
				a.startNewIn(info.Peek().Dir)
			})
		})
	})
}

// closeSpaceButton builds the button that closes the view, centered on the
// name.
func (a *App) closeSpaceButton() ui.Element {
	return a.iconButton("close-workspace", iconClose, "Close").Style(s.Margin((spaceNameHeight-controlHeight)/2, 0, 0, 0))
}

// skillsSection builds the skills of the Workspace and of its folders, as
// the Skills page of Settings draws them, without the global ones. Each says
// where it comes from by a name the person knows, and by no path.
func (a *App) skillsSection(info *ui.Memo[contract.WorkspaceInfo]) {
	a.section("Skills", func() {
		ui.Dynamic(func() {
			skills := a.spaces.skills.Get()
			if len(skills) == 0 {
				a.hint("No skills yet. Ask for one in a conversation here.")
				return
			}
			// Room parts the rows, with no line between them.
			ui.Column().Key("skills").Children(func() {
				for _, sk := range skills {
					a.spaceSkillRow(sk, a.skillHome(sk, info.Get()))
				}
			})
		})
	})
}

// skillHome names where a skill of a Workspace comes from: the bound folder
// that holds it, or the Workspace itself.
func (a *App) skillHome(sk contract.SkillInfo, w contract.WorkspaceInfo) string {
	if folder, ok := a.folderIn(w, filepath.Dir(sk.Path)); ok && sk.Layer != layerWorkspace {
		return filepath.Base(folder)
	}
	return "Workspace"
}
