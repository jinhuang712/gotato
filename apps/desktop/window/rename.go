package window

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renaming is a conversation whose title the person edits: in its row of
// the sidebar, or in the header. target says which, and draft holds the
// title as the field edits it.
type renaming struct {
	target *ui.Signal[renameTarget]
	draft  *ui.Signal[string]
	// fresh says the field is yet to select its text as it takes the focus.
	fresh bool
}

// renameTarget is the conversation whose title is edited, and whether in
// the header; the zero renameTarget is none.
type renameTarget struct {
	id       string
	inHeader bool
}

// newRenaming returns a renaming of no conversation.
func newRenaming() renaming {
	return renaming{target: ui.NewSignal(renameTarget{}), draft: ui.NewSignal("")}
}

// renaming reports whether the conversation id is being renamed in the
// header, or in its row when inHeader is false. A binding that calls it
// follows the rename.
func (a *App) renaming(id string, inHeader bool) bool {
	t := a.rename.target.Get()
	return t.id != "" && t.id == id && t.inHeader == inHeader
}

// startRename turns a conversation's title into a field, holding the
// title it has.
func (a *App) startRename(id string, inHeader bool) {
	title := ""
	if s, ok := a.session(id); ok {
		title = s.Title
	}
	a.rename.fresh = true
	a.rename.draft.Set(title)
	a.rename.target.Set(renameTarget{id: id, inHeader: inHeader})
}

// renameField builds the field a title is edited in: Enter keeps what it
// holds, Escape leaves the title as it was, and so does a blank one.
// Leaving the field keeps it too. The field takes the focus as it shows,
// with its text selected.
func (a *App) renameField() ui.Element {
	made := a.rename.target.Peek()
	field := ui.TextInputBase(a.rename.draft)
	return field.
		OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEnter && k.Mods == 0:
				a.keepRename(k.Text())
			case a.keys["escape"].matches(k.Key, k.Mods):
				a.rename.target.Set(renameTarget{})
			default:
				return false
			}
			return true
		}).
		Key("rename").Style(style.FontSize(sizeUI), style.TextColor(a.look.text), style.MinWidth(0)).
		OnFocus(func(on bool) {
			if on {
				a.selectFresh(field)
			}
		}).
		OnFocusLeave(func() {
			// [IMPORTANT] a field that goes after Enter, Escape or another rename must not end the rename that is on.
			if a.rename.target.Peek() == made {
				a.keepRename(a.rename.draft.Peek())
			}
		}).
		AutoFocus()
}

// selectFresh selects the whole title in field the first time it takes the
// focus.
func (a *App) selectFresh(field *ui.TextInputElement) {
	if !a.rename.fresh {
		return
	}
	a.rename.fresh = false
	field.SetTextSelection(0, len([]rune(a.rename.draft.Peek())))
}

// keepRename ends the edit of a title and sends the title to the Daemon.
// The list shows it at once, and the stored one again when the Daemon refuses.
func (a *App) keepRename(text string) {
	id, title := a.rename.target.Peek().id, strings.TrimSpace(text)
	a.rename.target.Set(renameTarget{})
	s, ok := a.session(id)
	if !ok || title == "" || title == s.Title || a.cfg.Backend == nil {
		return
	}
	sessions := slices.Clone(a.sessions.Peek())
	for i := range sessions {
		if sessions[i].ID == id {
			sessions[i].Title = title
		}
	}
	a.sessions.Set(sessions)
	go func() {
		if err := a.cfg.Backend.Rename(a.ctx, id, title); err != nil {
			a.cfg.Post(func() {
				a.problem.Set(problemOf("The conversation could not be renamed", err))
				a.reloadSessions()
			})
		}
	}()
}
