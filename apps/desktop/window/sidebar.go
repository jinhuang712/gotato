package window

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the sidebar, in points.
const (
	// sidePad is the room around the sidebar's rows.
	sidePad = 8
	// rowHeight is the height of an action's row, and rowPad the room left and
	// right in every row.
	rowHeight = 30
	rowPad    = 10
	// sideGap is the room between New conversation and the view button.
	sideGap = 2
)

// sideOn is an action of the sidebar whose view shows: filled, wherever the
// pointer is.
var sideOn = style.Of(style.Background(colors.fill2), style.Hover(style.Background(colors.fill2)),
	style.Pressed(style.Background(colors.fill2)), style.TextColor(colors.text))

// sidebar builds the left pane: New conversation, the list of conversations,
// and at its foot Settings. It holds conversations only, and while Settings
// show, their pages in their place.
func (a *App) sidebar(bar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Height(style.Fill), style.Background(a.look.chrome), style.When(a.showsContext, style.Background(a.look.fill))).Children(func() {
		ui.Box().Style(style.Height(func() style.Length { return style.Px(max(bar.Get().Height, headerHeight)) }), style.NoShrink(true)).DragWindow()
		ui.Show(a.settingsShown, a.settingsSide, func() {
			ui.Column().Style(style.Padding(0, sidePad, sidePad, sidePad), style.NoShrink(true)).Children(func() {
				ui.Row().Style(style.Gap(sideGap)).Children(func() {
					a.sideAction("new", iconCompose, "New conversation").Style(style.Grow(1), style.MinWidth(0)).OnClick(a.startNew)
					a.viewButton()
				})
				a.sideAction("search", iconSearch, "Search").Style(style.When(a.showsSearch, sideOn)).OnClick(a.OpenSearch)
			})
			a.conversations()
			a.sideFoot()
		})
	})
}

// sidePane builds the sidebar and the hairline after it in a pane whose
// width opens and closes as the sidebar shows and hides. The sidebar keeps
// its width inside, so nothing in it wraps anew as it moves.
func (a *App) sidePane(bar ui.Reader[ui.TitleBar]) {
	w := ui.AnimateTo(func() float32 {
		if !a.sideShown() {
			return 0
		}
		return sidebarWidth + 1
	}, foldMotion)
	ui.Row().Key("side-pane").Hidden(func() bool { return w.Get() == 0 }).
		Style(style.NoShrink(true), style.Align(style.Stretch), style.Justify(style.End), style.Overflow(style.ClipX),
			style.Width(func() style.Length { return style.Px(w.Get()) })).
		Children(func() {
			a.sidebar(bar)
			ui.Show(a.showsContext, func() { ui.Box().Style(style.Width(1), style.Background(a.look.fill)) }, a.divider)
		})
}

// sideAction builds one action row of the sidebar: an icon and a label.
func (a *App) sideAction(key string, svg *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Key("side-"+key).
		Style(style.Height(rowHeight), style.Padding(0, rowPad, 0, rowPad), style.Radius(radiusControl), style.TextColor(a.look.text2), style.FontSize(sizeUI), ground).
		Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(gapLoose)).Children(func() {
				ui.Icon(svg).Style(style.Width(iconSize), style.Height(iconSize))
				ui.Text(label).Style(style.SingleLine(true))
			})
		})
}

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

// remove deletes a conversation that has no Run in flight, and closes it
// when it is the open one.
func (a *App) remove(id string) {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		err := a.cfg.Backend.Delete(a.ctx, id)
		a.cfg.Post(func() {
			if err != nil {
				a.problem.Set(problemOf("The conversation could not be deleted", err))
				return
			}
			if cv := a.convs[id]; cv != nil {
				cv.stop()
				delete(a.convs, id)
			}
			a.setPin(id, false)
			if a.selected.Peek() == id {
				a.startNew()
			}
			a.reloadSessions()
		})
	}()
}

// titleOf is the title a conversation shows.
func titleOf(s contract.SessionInfo) string {
	if s.Title != "" {
		return s.Title
	}
	return "New conversation"
}

// sideFoot builds the foot of the sidebar: Settings, filled while the
// Settings view shows. How the Daemon stands is said over the composer
// when something is wrong, and in Settings.
func (a *App) sideFoot() {
	ui.Column().Style(style.NoShrink(true), style.Padding(sidePad)).Children(func() {
		a.sideAction("settings", iconSettings, "Settings").
			Style(style.Dynamic(func() style.Attr {
				if a.settingsShown.Get() {
					return sideOn
				}
				return style.Attr{}
			})).
			OnClick(a.ToggleSettings)
	})
}

// The lengths an age is counted in.
const (
	day  = 24 * time.Hour
	week = 7 * day
)

// age writes how long ago something happened in a few characters: now, 12m,
// 2h, 3d, 5w.
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < day:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < week:
		return fmt.Sprintf("%dd", int(d/day))
	default:
		return fmt.Sprintf("%dw", int(d/week))
	}
}

// nextMinute is how long until the age counted from at changes, and false for
// one past an hour, which no timer follows.
func nextMinute(at, now time.Time) (time.Duration, bool) {
	d := now.Sub(at)
	return (d/time.Minute+1)*time.Minute - d, d < time.Hour
}

// nextAge is how long until the next age of a row under an hour changes,
// and false when no row shows one: an age in hours waits for the list to
// change.
func nextAge(sessions []contract.SessionInfo, now time.Time) (time.Duration, bool) {
	var wait time.Duration
	found := false
	for _, s := range sessions {
		if next, ok := nextMinute(s.UpdatedAt, now); ok && !s.Running && (!found || next < wait) {
			wait, found = next, true
		}
	}
	return wait, found
}

// short writes a path with the home directory as "~".
func (a *App) short(path string) string {
	if a.cfg.Home != "" && (path == a.cfg.Home || strings.HasPrefix(path, a.cfg.Home+"/")) {
		return "~" + strings.TrimPrefix(path, a.cfg.Home)
	}
	return path
}

// startNew opens an empty conversation: its Session is created with its
// first message.
func (a *App) startNew() {
	a.started.Update(func(n int) int { return n + 1 })
	a.problem.Set("")
	a.collapseInspection()
	a.selected.Set("")
	a.settingsShown.Set(false)
	a.closeWorkspace()
	a.closeSearch()
	a.pickedModel.Set("")
	a.pickedEffort.Set("")
	a.focusComposer()
}
