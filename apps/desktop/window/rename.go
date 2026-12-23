package window

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renaming is a conversation whose title the person edits: in its row of
// the sidebar, or in the header. target says which, and draft holds the
// title as the field edits it.
type renaming struct {
	kit

	prefs *preferences
	convs *conversations
	// problem says what could not be done, and reload asks for the titles the
	// Daemon has.
	problem *ui.Signal[string]
	reload  func()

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
func newRenaming(k kit, prefs *preferences, convs *conversations, problem *ui.Signal[string], reload func()) renaming {
	return renaming{kit: k, prefs: prefs, convs: convs, problem: problem, reload: reload, target: ui.NewSignal(renameTarget{}), draft: ui.NewSignal("")}
}

// on reports whether the title of a conversation is being edited where t says.
// A binding that calls it follows the rename.
func (r *renaming) on(t renameTarget) bool {
	now := r.target.Get()
	return now.id != "" && now == t
}

// start turns the title of a conversation into a field where t says, holding
// the title it has.
func (r *renaming) start(t renameTarget) {
	title := ""
	if s, ok := r.convs.session(t.id); ok {
		title = s.Title
	}
	r.fresh = true
	r.draft.Set(title)
	r.target.Set(t)
}

// field builds the field a title is edited in: Enter keeps what it holds,
// Escape leaves the title as it was, and so does a blank one. Leaving the
// field keeps it too. The field takes the focus as it shows, with its text
// selected.
func (r *renaming) field() ui.Element {
	made := r.target.Peek()
	field := ui.TextInputBase(r.draft)
	return field.
		OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEnter && k.Mods == 0:
				r.keep(k.Text())
			case r.prefs.keys["escape"].matches(k.Key, k.Mods):
				r.target.Set(renameTarget{})
			default:
				return false
			}
			return true
		}).
		Key("rename").Style(style.FontSize(sizeUI), style.TextColor(r.look.text), style.MinWidth(0)).
		OnFocus(func(on bool) {
			if on {
				r.selectFresh(field)
			}
		}).
		OnFocusLeave(func() {
			// [IMPORTANT] a field that goes after Enter, Escape or another rename must not end the rename that is on.
			if r.target.Peek() == made {
				r.keep(r.draft.Peek())
			}
		}).
		AutoFocus()
}

// selectFresh selects the whole title in field the first time it takes the
// focus.
func (r *renaming) selectFresh(field *ui.TextInputElement) {
	if !r.fresh {
		return
	}
	r.fresh = false
	field.SetTextSelection(0, len([]rune(r.draft.Peek())))
}

// keep ends the edit of a title and sends the title to the Daemon. The list
// shows it at once, and the stored one again when the Daemon refuses.
func (r *renaming) keep(text string) {
	id, title := r.target.Peek().id, strings.TrimSpace(text)
	r.target.Set(renameTarget{})
	s, ok := r.convs.session(id)
	if !ok || title == "" || title == s.Title {
		return
	}
	r.convs.rename(id, title, func(err error) {
		r.problem.Set(problemOf("The conversation could not be renamed", err))
		r.reload()
	})
}
