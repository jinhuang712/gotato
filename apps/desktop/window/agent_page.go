package window

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// This file opens the conversation of a sub-agent in the place of the one that
// started it, and leads back. The card of the sub-agent grows into its conversation,
// and the conversation folds into the card again.

// agentDoor is the card a person opened a sub-agent at: the conversation that shows
// it, and its item there.
type agentDoor struct{ conversation, item string }

// doorCard and doorName are what a card and the conversation behind it share, so
// that the one becomes the other: the card itself, and the name on it.
type (
	doorCard agentDoor
	doorName agentDoor
)

// The motions of a door. The card grows without a bounce, and what stands still
// fades, also for a person who asks for less motion.
var (
	doorMotion = ui.Animation{Spring: ui.SpringOptions{Duration: doorTime}}
	doorFade   = ui.Animation{Duration: doorFadeTime, Ease: ui.EaseOut, NonMotion: true}
)

const (
	doorTime     = 380 * time.Millisecond
	doorFadeTime = 260 * time.Millisecond
	// doorSettles is how long a door takes until nothing of it moves.
	doorSettles = 700 * time.Millisecond
	// doorPasses is how long the name takes to pass the line under the title.
	doorPasses = 220 * time.Millisecond
	// doorLit is how long the card that a person came back to stays lit.
	doorLit = 900 * time.Millisecond
)

// show makes a conversation the open one, which the person came to through doors.
func (c *conversations) show(id string, doors ...agentDoor) {
	c.doors.Set(doors)
	c.selected.Set(id)
}

// root is the conversation of the list that the open one belongs to: the first of
// those that the person came through, or itself.
func (c *conversations) root() string {
	if doors := c.doors.Get(); len(doors) > 0 {
		return doors[0].conversation
	}
	return c.selected.Get()
}

// door is the one that the open conversation was opened at, and the zero one for a
// conversation of the list.
func (c *conversations) door() agentDoor {
	if doors := c.doors.Get(); len(doors) > 0 {
		return doors[len(doors)-1]
	}
	return agentDoor{}
}

// way is the conversations from the root to the open one.
func (c *conversations) way() []string {
	doors := c.doors.Get()
	way := make([]string, 0, len(doors)+1)
	for _, d := range doors {
		way = append(way, d.conversation)
	}
	return append(way, c.selected.Get())
}

// holds reports whether a conversation is the open one or one that the person goes
// back to from there, for a handler.
func (c *conversations) holds(id string) bool {
	return slices.Contains(ui.Untrack(c.way), id)
}

// hosts are the conversations of the way that the window has.
func (c *conversations) hosts() []*conversation {
	c.followed.Get()
	var hosts []*conversation
	for _, id := range c.way() {
		if cv := c.byID[id]; cv != nil {
			c.adopt(cv)
			hosts = append(hosts, cv)
		}
	}
	return hosts
}

// openAgent opens the conversation of the sub-agent that a card is of, at the item
// of the card. A detached one is a conversation of the list.
func (a *App) openAgent(id, item string) {
	if id == "" {
		return
	}
	if ui.Untrack(func() bool { _, _, started := a.convs.agent(id); return !started }) {
		a.open(id)
		return
	}
	door := agentDoor{a.convs.selected.Peek(), item}
	doors := append(slices.Clone(a.convs.doors.Peek()), door)
	a.page.opens.Set(door)
	a.page.hold()
	a.panes.close()
	a.draft.focus()
	a.enter(id, doors...)
}

// leaveAgent goes back to the conversation that shows the card of the open one.
func (a *App) leaveAgent() {
	doors := a.convs.doors.Peek()
	if len(doors) == 0 {
		return
	}
	a.page.opens.Set(agentDoor{})
	a.page.hold()
	last := doors[len(doors)-1]
	a.page.lit.Set(last)
	a.panes.close()
	a.draft.focus()
	a.enter(last.conversation, doors[:len(doors)-1]...)
}

// inAgent reports whether a sub-agent is open. A binding that calls it follows which
// conversation is.
func (a *App) inAgent() bool { return a.convs.door() != agentDoor{} }

// agentPage is what the window keeps of the opened sub-agent while a door moves.
type agentPage struct {
	// over is what the pages of a conversation and its sub-agents lie in.
	over ui.Element
	// size is what a page is laid out at while it grows or shrinks, so that its
	// text keeps its lines, and the zero one while it stands.
	size *ui.Signal[ui.Rect]
	// opens is the card that grows, which holds only its name by then, and lit the
	// one that a person came back to, for a moment.
	opens, lit *ui.Signal[agentDoor]
}

func newAgentPage() *agentPage {
	return &agentPage{size: ui.NewSignal(ui.Rect{}), opens: ui.NewSignal(agentDoor{}), lit: ui.NewSignal(agentDoor{})}
}

// hold keeps the page at the size it has, as a door starts to move.
func (p *agentPage) hold() {
	p.size.Set(p.over.LayoutBounds())
	ui.Flush()
}

// follow ends what a door does for a moment only.
func (p *agentPage) follow() {
	c := ui.Current()
	var settles, dims pause
	ui.OnCleanup(settles.end)
	ui.OnCleanup(dims.end)
	ui.Watch(p.size.Get, func(now, _ ui.Rect) {
		if now != (ui.Rect{}) {
			settles.after(c, doorSettles, func() {
				p.size.Set(ui.Rect{})
				p.opens.Set(agentDoor{})
			})
		}
	})
	ui.Watch(p.lit.Get, func(now, _ agentDoor) {
		if now != (agentDoor{}) {
			dims.after(c, doorLit, func() { p.lit.Set(agentDoor{}) })
		}
	})
}

// pages builds what is over the dock: the open conversation, or the greeting of a new
// one. A sub-agent and the conversation that started it lie one over the other as the
// one takes the place of the other. Any other change shows at once.
func (a *App) pages() {
	ui.DynamicOn(func() string {
		if a.convs.current() == nil {
			return ""
		}
		return a.convs.root()
	}, func(root string) {
		if root == "" {
			a.greeting()
			return
		}
		// The first page shows at once, and one that takes its place comes in.
		var comes s.Attr
		ui.Column().Key("pages").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(a.convs.currentID, func(id string) {
				if cv := a.convs.byID[id]; cv != nil {
					a.conversationPage(cv, comes)
				}
				comes = s.Enter(s.Opacity(0))
			})
		})
	})
}

// conversationPage builds a conversation over the whole of its place, which it takes as
// comes says.
func (a *App) conversationPage(cv *conversation, comes s.Attr) {
	door := ui.Untrack(a.convs.door)
	page := ui.Column().Key("page").Style(filling, s.Background(colors.canvas), s.Exit(s.Opacity(0)), comes)
	stream := func() { ui.Show(cv.read, func() { a.stream(cv) }) }
	if (door == agentDoor{}) {
		page.Style(ui.Animate(&ui.Transition{Animation: doorFade})).Children(stream)
		return
	}
	page.Style(s.Overflow(s.Clip), doorLook(doorCard(door)))
	page.Children(func() {
		ui.Column().Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
			if at := a.page.size.Get(); at != (ui.Rect{}) {
				return s.Of(s.Width(at.W), s.Height(at.H))
			}
			return s.Of(s.Width(s.Fill), s.Height(s.Fill))
		})).Children(stream)
	})
}

// doorLook is the motion between two elements that share match. They only fade for a
// person who asks for less motion.
func doorLook(match any) s.Attr {
	if ui.Untrack(ui.Current().Preferences).ReduceMotion {
		return ui.Animate(&ui.Transition{Animation: doorFade})
	}
	return ui.Animate(&ui.Transition{Animation: doorMotion, Colors: true, Match: match, Fly: true})
}

// backButton builds the way back from a sub-agent, in the place of the sidebar's
// toggle.
func (a *App) backButton() {
	iconButton("agent-back", iconChevronLeft, "Back").OnClick(a.leaveAgent)
}

// agentTitle builds the two lines of the header for the sub-agent opened at a door:
// its name, and the conversation that it belongs to, which leads back.
func (a *App) agentTitle(door agentDoor) {
	// The name passes the line on its way.
	after := doorFade
	after.Delay = doorPasses
	fades := s.Of(ui.Animate(&ui.Transition{Animation: after}), s.Enter(s.Opacity(0)))
	ui.Text(a.title).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.LineHeight(titleLine), s.SingleLine(true), s.MaxWidth(s.Fill), doorLook(doorName(door)), s.Enter(s.Opacity(0)))
	back := ui.ButtonBase().Key("agent-of").OnClick(a.leaveAgent)
	back.Style(s.FontSize(sizeUnder), s.LineHeight(titleLine), s.TextColor(colors.muted), s.MaxWidth(s.Fill), s.Radius(radiusControl), s.Padding(1, gapTight), s.Margin(0, 0, 0, -gapTight), ground, fades)
	back.Children(func() {
		ui.Text(func() string { return "Sub-agent of " + a.nameOf(door.conversation) }).Style(s.SingleLine(true), s.MinWidth(0))
	})
}

// nameOf is what the window calls a conversation: a sub-agent as its card does, any
// other by its title. A binding that calls it follows either.
func (a *App) nameOf(id string) string {
	info, of, started := a.convs.agentOf(id)
	if !started {
		return info.Title
	}
	of.state()
	if call := of.callOf(id); call != nil {
		return agentName(call.Tool)
	}
	return info.Title
}

// agentOf finds a conversation by its Session, and the one that started it when it is
// a sub-agent.
func (c *conversations) agentOf(id string) (info contract.SessionInfo, of *conversation, started bool) {
	if h, _, ok := c.agent(id); ok {
		if of := c.byID[h.Parent]; of != nil {
			return h.SessionInfo, of, true
		}
		return h.SessionInfo, nil, false
	}
	info, _ = c.session(id)
	return info, nil, false
}

// agentItems are the entries of the header's menu for a sub-agent.
func (a *App) agentItems(m *letterMenu, cv *conversation) {
	facts := ui.Untrack(func() agentFacts {
		_, of, started := a.convs.agentOf(cv.id)
		if !started {
			return agentFacts{state: agentDone}
		}
		h, _, _ := a.convs.agent(cv.id)
		return a.convs.factsOf(a.convs.agentNow(h), of.id)
	})
	a.controlItems(m, facts)
	m.Separator()
	a.shareItems(m, cv)
	m.Separator()
	m.Item("Open Context", ui.KeyO).Icon(iconLayers).OnClick(func() { a.panes.showContext("") })
	m.Item("Compact now", ui.KeyC).DisabledWhen(a.convs.menuRunning(cv.id)).OnClick(func() { a.compact(cv) })
}
