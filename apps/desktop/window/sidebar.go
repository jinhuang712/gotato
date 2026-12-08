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
	// rowHeight is the height of one conversation's row, and rowPad the room
	// left and right of its title.
	rowHeight = 30
	rowPad    = 10
	// dotSize is the size of the mark of a running conversation.
	dotSize = 6
)

// The grounds of the sidebar's rows. rowOpen is the row of the open
// conversation: filled, and one step stronger while it presses. rowShut is
// any other row, filled under the pointer. sideOn is an action of the
// sidebar whose view shows: filled, wherever the pointer is.
var (
	rowOpen = style.Of(style.Background(colors.fill2), style.Hover(style.Background(colors.fill2)),
		style.Pressed(style.Background(colors.line2)), style.TextColor(colors.text))
	rowShut = style.Of(ground, style.TextColor(colors.text2))
	sideOn  = style.Of(style.Background(colors.fill2), style.Hover(style.Background(colors.fill2)),
		style.Pressed(style.Background(colors.fill2)), style.TextColor(colors.text))
)

// sidebar builds the left pane: New conversation, the list of conversations,
// and at its foot Settings. It holds conversations only.
func (a *App) sidebar(bar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Height(style.Fill), style.Background(a.look.chrome)).Children(func() {
		ui.Box().Style(style.Height(func() style.Length { return style.Px(max(bar.Get().Height, headerHeight)) }), style.NoShrink(true)).DragWindow()
		ui.Column().Style(style.Padding(0, sidePad, sidePad, sidePad), style.NoShrink(true)).Children(func() {
			a.sideAction("new", iconCompose, "New conversation").OnClick(a.startNew)
		})
		a.conversations()
		a.sideFoot()
	})
}

// sidePane builds the sidebar and the hairline after it in a pane whose
// width opens and closes as the sidebar shows and hides. The sidebar keeps
// its width inside, so nothing in it wraps anew as it moves.
func (a *App) sidePane(bar ui.Reader[ui.TitleBar]) {
	w := ui.AnimateTo(func() float32 {
		if a.sidebarHidden.Get() {
			return 0
		}
		return sidebarWidth + 1
	}, foldMotion)
	ui.Row().Key("side-pane").Hidden(func() bool { return w.Get() == 0 }).
		Style(style.NoShrink(true), style.Align(style.Stretch), style.Justify(style.End), style.Overflow(style.ClipX),
			style.Width(func() style.Length { return style.Px(w.Get()) })).
		Children(func() {
			a.sidebar(bar)
			a.divider()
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

// conversations builds the flat list of conversations, most recent first.
// The ages it shows follow the clock: tick changes as the next age under an
// hour changes.
func (a *App) conversations() {
	tick := ui.NewSignal(0)
	a.followAges(tick)
	ui.List(a.sessions, func(s contract.SessionInfo) string { return s.ID }, func(s contract.SessionInfo, _ ui.ListRow) {
		a.conversationRow(s, tick)
	}).Style(style.Grow(1), style.MinHeight(0), style.Padding(0, sidePad), style.Gap(1))
}

// followAges moves tick on as the next age of a row under an hour changes,
// and waits for nothing while no row shows one.
func (a *App) followAges(tick *ui.Signal[int]) {
	c := ui.Current()
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	ui.Watch(func() time.Time {
		tick.Get()
		now := a.cfg.Now()
		wait, ok := nextAge(a.sessions.Get(), now)
		if !ok {
			return time.Time{}
		}
		return now.Add(wait)
	}, func(at, _ time.Time) {
		cancel()
		cancel = func() {}
		if at.IsZero() {
			return
		}
		cancel = c.After(at.Sub(a.cfg.Now()), func() { tick.Set(tick.Peek() + 1) })
	})
}

// conversationRow builds one conversation: its title, and its age or the
// mark of a Run in flight. While the person renames it, its title is a
// field. A row is made anew as its Session changes in the list.
func (a *App) conversationRow(s contract.SessionInfo, tick *ui.Signal[int]) {
	ui.Show(func() bool { return a.renaming(s.ID, false) }, func() {
		field := ui.Row().Key(s.ID).Style(style.Height(rowHeight), style.Padding(0, rowPad, 0, rowPad))
		a.floating(field, radiusControl).Children(func() { a.renameField().Style(style.Grow(1)) })
	}, func() {
		row := ui.ButtonBase().Key(s.ID).Style(style.Height(rowHeight), style.Padding(0, rowPad, 0, rowPad), style.Radius(radiusControl), style.FontSize(sizeUI),
			style.Dynamic(func() style.Attr {
				if a.selected.Get() == s.ID {
					return rowOpen
				}
				return rowShut
			}))
		row.Children(func() { a.rowContent(s, tick) })
		a.rowMenu(row, s)
		row.OnClick(func() { a.open(s.ID) })
	})
}

// rowContent builds what a conversation's row shows: its title, and its
// age, which follows tick, or the mark of a Run in flight.
func (a *App) rowContent(s contract.SessionInfo, tick *ui.Signal[int]) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(gapLoose)).Children(func() {
		ui.Text(titleOf(s)).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if s.Running {
			a.liveDot()
			return
		}
		ui.Text(func() string {
			tick.Get()
			return age(a.cfg.Now().Sub(s.UpdatedAt))
		}).Style(style.FontSize(sizeCaption), style.TextColor(a.look.muted))
	})
}

// rowMenu gives a conversation's row its menu: Rename, Copy the Session
// ID, and Delete while no Run goes.
func (a *App) rowMenu(row ui.Element, s contract.SessionInfo) {
	c := ui.Current()
	row.PopoverMenu(func(m *ui.Menu) {
		menuLook(m)
		m.Item("Rename").OnClick(func() { a.startRename(s.ID, false) })
		m.Item("Copy the Session ID").OnClick(func() { c.WriteClipboard(s.ID) })
		m.Separator()
		m.Item("Delete the conversation").Disabled(s.Running).OnClick(func() { a.remove(s.ID) })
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
			case k.Key == ui.KeyEscape && k.Mods == 0:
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
// The list shows it at once.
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
			a.cfg.Post(func() { a.problem.Set(err.Error()) })
		}
	}()
}

// liveDot builds the mark of a running conversation: a dot that pulses as
// the live line of a Run does, painting itself so that it builds nothing.
func (a *App) liveDot() {
	ink := a.look.text2
	ui.Box().Style(style.Width(dotSize), style.Height(dotSize), style.NoShrink(true)).Label("Running").Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, ink.Alpha(pulseAt(p.Now())), dotSize/2)
		pulseNext(p)
	})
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
				a.problem.Set(err.Error())
				return
			}
			if cv := a.convs[id]; cv != nil {
				cv.stop()
				delete(a.convs, id)
			}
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

// nextAge is how long until the next age of a row under an hour changes,
// and false when no row shows one: an age in hours waits for the list to
// change.
func nextAge(sessions []contract.SessionInfo, now time.Time) (time.Duration, bool) {
	var wait time.Duration
	found := false
	for _, s := range sessions {
		d := now.Sub(s.UpdatedAt)
		if s.Running || d >= time.Hour {
			continue
		}
		next := (d/time.Minute+1)*time.Minute - d
		if !found || next < wait {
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
	a.selected.Set("")
	a.settingsShown.Set(false)
	a.pickedModel.Set("")
	a.pickedEffort.Set("")
	a.focusComposer()
}
