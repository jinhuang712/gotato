package window

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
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

// sidebar builds the left pane: New conversation, the list of conversations,
// and at its foot Settings. It holds conversations only.
func (a *App) sidebar(c *ui.Context, bar ui.TitleBar) {
	top := max(bar.Height, headerHeight)
	ui.Column(c).Width(sidebarWidth).Shrink(0).FillHeight().Background(a.look.chrome).Children(func() {
		ui.Box(c).Height(top).Shrink(0).DragWindow()
		ui.Column(c).Padding(0, sidePad, sidePad, sidePad).Shrink(0).Children(func() {
			if a.sideAction(c, "new", iconCompose, "New conversation").Clicked() {
				a.startNew()
			}
		})
		a.conversations(c)
		a.sideFoot(c)
	})
}

// sidePane builds the sidebar and the hairline after it in a pane whose
// width opens and closes as the sidebar shows and hides. The sidebar keeps
// its width inside, so nothing in it wraps anew as it moves.
func (a *App) sidePane(c *ui.Context, bar ui.TitleBar) {
	target := float32(sidebarWidth + 1)
	if a.sidebarHidden {
		target = 0
	}
	pane := ui.Row(c.Key("side-pane")).Shrink(0).AlignItems(ui.Stretch).Justify(ui.End).ClipX()
	w := pane.AnimateWith("width", target, foldTime, ui.EaseOut)
	pane.Width(w)
	if w == 0 {
		pane.Hidden(true)
		return
	}
	pane.Children(func() {
		a.sidebar(c, bar)
		a.divider(c)
	})
}

// sideAction builds one action row of the sidebar: an icon and a label.
func (a *App) sideAction(c *ui.Context, key string, svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c.Key("side-" + key)).Height(rowHeight).PaddingX(rowPad).Radius(radiusControl).
		TextColor(a.look.text2).FontSize(sizeUI)
	a.ground(b)
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(gapLoose).Children(func() {
			ui.Icon(c, svg).Size(iconSize, iconSize)
			ui.Text(c, label).SingleLine()
		})
	})
	return b
}

// conversations builds the flat list of conversations, most recent first.
func (a *App) conversations(c *ui.Context) {
	a.rows.Key = func(i int) any { return a.sessions[i].ID }
	ui.List(c, &a.rows, len(a.sessions), func(i int) {
		a.conversationRow(c, a.sessions[i])
	}).Grow(1).MinHeight(0).Padding(0, sidePad).Gap(1)
}

// conversationRow builds one conversation: its title, and its age or the
// mark of a Run in flight.
func (a *App) conversationRow(c *ui.Context, s contract.SessionInfo) {
	row := ui.ButtonBase(c.Key(s.ID)).Height(rowHeight).PaddingX(rowPad).Radius(radiusControl).FontSize(sizeUI)
	switch {
	case s.ID == a.selected && row.Pressed():
		row.Background(a.look.line2).TextColor(a.look.text)
	case s.ID == a.selected:
		row.Background(a.look.fill2).TextColor(a.look.text)
	default:
		a.ground(row)
		row.TextColor(a.look.text2)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(gapLoose).Children(func() {
			ui.Text(c, titleOf(s)).SingleLine().Grow(1).MinWidth(0)
			if s.Running {
				a.liveDot(c)
				return
			}
			ui.Text(c, age(a.cfg.Now().Sub(s.UpdatedAt))).FontSize(sizeCaption).TextColor(a.look.muted)
		})
	})
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("Copy the Session ID").Chosen() {
			c.WriteClipboard(s.ID)
		}
		m.Separator()
		if m.Item("Delete the conversation").Disabled(s.Running).Chosen() {
			a.remove(s.ID)
		}
	})
	if row.Clicked() {
		a.open(s.ID)
	}
}

// liveDot builds the mark of a running conversation: a dot that pulses as
// the live line of a Run does, painting itself so that it builds nothing.
func (a *App) liveDot(c *ui.Context) {
	ink := a.look.text2
	ui.Box(c).Size(dotSize, dotSize).Shrink(0).Label("Running").Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, ink.Alpha(pulseAt(p.Now())), dotSize/2)
		p.AnimationFrameRate(pulseRate)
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
				a.problem = err.Error()
				return
			}
			if cv := a.convs[id]; cv != nil {
				cv.stop()
				delete(a.convs, id)
			}
			if a.selected == id {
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

// sideFoot builds the foot of the sidebar: Settings. How the Daemon stands
// is said over the composer when something is wrong, and in Settings.
func (a *App) sideFoot(c *ui.Context) {
	ui.Column(c).Shrink(0).Padding(sidePad).Children(func() {
		settings := a.sideAction(c, "settings", iconSettings, "Settings")
		if a.settingsShown {
			settings.Background(a.look.fill2).TextColor(a.look.text)
		}
		if settings.Clicked() {
			a.ToggleSettings()
		}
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
	a.selected, a.settingsShown = "", false
	a.pickedModel, a.pickedEffort = "", ""
	a.composer.Focus()
}
