package window

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// spaceNameHeight is the height of the Workspace's name in the view, a
// button or the field it turns into.
const spaceNameHeight = 34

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
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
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

// failLine builds the reason the Daemon gave for refusing a change of part,
// while it stands.
func (a *App) failLine(part string) {
	ui.Show(func() bool { return a.spaces.edit.failedAt(part) != "" }, func() {
		ui.Text(func() string { return sentence(a.spaces.edit.failedAt(part)) }).Style(s.FontSize(sizeUI), s.TextColor(a.look.bad))
	})
}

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

// changeSpace sends a change of a Workspace. The list takes the Workspace the
// Daemon answers with, and a refusal is said beside part.
func (a *App) changeSpace(id string, change contract.ChangeWorkspace, part string) {
	if a.cfg.Backend == nil {
		return
	}
	a.spaces.edit.failed.Set(spaceFail{})
	go func() {
		w, err := a.cfg.Backend.ChangeWorkspace(a.ctx, id, change)
		a.cfg.Post(func() {
			if err != nil {
				a.spaces.edit.failed.Set(spaceFail{part, reasonOf(err)})
				return
			}
			a.replaceSpace(w)
			if change.Folders != nil {
				a.loadSpaceSkills()
				a.refreshRules()
			}
		})
	}()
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

// hint builds a quiet line of what a section holds when it holds nothing.
func (a *App) hint(text string) {
	ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(a.look.muted), s.Padding(gapTight, 0))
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
