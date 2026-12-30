package window

import (
	"cmp"
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the card of a sub-agent, in points: it is one line high, and as wide
// as the column when that is narrower.
const (
	agentCardWide = 400
	agentCardTall = 28
	agentCardPad  = 10
	// agentCardGap is the room over and under it, beside that of two lines of work.
	agentCardGap = 2
	// agentCardRise is how far under its place a new one comes in.
	agentCardRise = 6
)

// agentFresh is how long after its call began a card comes in as a new one.
const agentFresh = time.Second

// agentMotion is how a card comes in and how a part of it takes the place of
// another.
var agentMotion = ui.Animation{Duration: foldTime, Ease: ui.EaseOut}

// spawnLine builds a spawn call where it happened: the card of the sub-agent it
// started, or the line of a tool call when it started none.
func (a *App) spawnLine(v *streamView, it *timeline.Item, at markAt) {
	ui.Show(func() bool {
		v.cv.state()
		_, ok := v.cv.spawned(it.Tool)
		return ok
	}, func() {
		a.agentCard(v, it.ID, it)
	}, func() {
		a.toolLine(v, it, at)
	})
}

// report builds the report of a sub-agent that stands apart from the work that
// started it: the card of that sub-agent once more, or the message as it came when
// the conversation has no call that started one.
func (a *App) report(v *streamView, it *timeline.Item) {
	call := v.cv.callOf(it.From.ID)
	if call == nil {
		a.userMessage(v, it)
		return
	}
	a.agentCard(v, it.ID, call)
}

// callOf is the spawn call that started a sub-agent, or nil.
func (cv *conversation) callOf(id string) *timeline.Item {
	items := cv.live.Peek().Items()
	at := lastFunc(items, func(it *timeline.Item) bool {
		if !delegates(it) {
			return false
		}
		h, _ := cv.listedOf(it.Tool)
		return cmp.Or(it.Tool.Metadata[contract.MetaSessionID], h.ID) == id
	})
	if at < 0 {
		return nil
	}
	return items[at]
}

// briefAgents builds the cards of the sub-agents of live work at the brief level,
// under the one line of its other calls.
func (a *App) briefAgents(v *streamView, key string, row func() streamRow) {
	shows := func() bool { return a.rolls(v.cv, key) && row().live && row().agents > 0 }
	ui.Show(shows, func() {
		ui.Column().Style(s.Gap(workGap), foldsAway).Children(func() {
			ui.For(func() []*timeline.Item {
				var calls []*timeline.Item
				for _, it := range row().work {
					if delegates(it) {
						calls = append(calls, it)
					}
				}
				return calls
			}, func(it *timeline.Item) string { return it.ID }, func(it *timeline.Item) { a.workItem(v, key, it) })
		})
	})
}

// agentCard builds the card of the sub-agent that call started, for the item id of
// the stream: its name, its state, one sentence and its time. A click opens its
// conversation, which the card grows into.
func (a *App) agentCard(v *streamView, id string, call *timeline.Item) {
	name, door := agentName(call.Tool), agentDoor{v.cv.id, id}
	facts := ui.NewMemo(func() agentFacts { return v.cv.agentFacts(call) })
	card := ui.ButtonBase().Key("agent-" + id).Label(func() string {
		f := facts.Get()
		return name + ", " + strings.TrimSpace(agentSigns[f.state].name+" "+f.said)
	})
	card.Style(s.AlignSelf(s.Start), s.Width(agentCardWide), s.MaxWidth(s.Fill), s.Height(agentCardTall), s.Margin(agentCardGap, 0), s.Align(s.Start), s.Justify(s.Start), s.Overflow(s.Clip),
		s.Radius(radiusControl), s.Background(colors.fill), s.Hover(s.Background(colors.fill2)), s.When(func() bool { return a.page.lit.Get() == door }, s.Background(colors.fill2)),
		doorLook(doorCard(door)))
	if a.now().Sub(call.Tool.Started) < agentFresh {
		card.Style(s.Enter(s.Opacity(0), s.Y(agentCardRise)))
	}
	card.Children(func() {
		// The line keeps its size while the card grows.
		line := ui.Row().Style(s.Width(agentCardWide), s.MaxWidth(s.Fill), s.Height(agentCardTall), s.NoShrink(true), s.Padding(0, agentCardPad), s.Gap(gapLoose), s.Align(s.Center))
		line.Children(func() {
			a.agentLine(facts, s.When(func() bool { return a.page.opens.Get() == door }, s.Opacity(0)), func() {
				ui.Spans(func() []ui.Span { return foundSpans(v.spot.Get(), id, "", name) }).
					Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), doorLook(doorName(door)))
			})
		})
	})
	card.OnClick(func() { a.openAgent(ui.Untrack(facts.Get).id, id) })
	a.agentMenu(card, id, call, facts)
}

// agentLine builds what a card holds, with the name that name builds and look for all
// the rest. A part that takes the place of another fades in there.
func (a *App) agentLine(facts *ui.Memo[agentFacts], look s.Attr, name func()) {
	stands := false
	fresh := func() s.Attr {
		if !stands {
			return s.Attr{}
		}
		return s.Of(ui.Animate(&ui.Transition{Animation: agentMotion}), s.Enter(s.Opacity(0)))
	}
	state := func() agentState { return facts.Get().state }
	small := s.Of(s.FontSize(sizeCaption), s.SingleLine(true))
	kept := s.Of(s.NoShrink(true), look)
	ui.Row().Style(kept).Children(func() {
		ui.DynamicOn(state, func(now agentState) { agentMark(now, fresh()) })
	})
	name()
	ui.Row().Style(kept).Children(func() {
		ui.DynamicOn(state, func(now agentState) {
			ui.Text(agentSigns[now].name).Style(small, s.FontWeight(weightMedium), s.TextColor(agentSigns[now].ink), fresh())
		})
	})
	speaks := func() bool { return facts.Get().said != "" }
	ui.Row().Style(s.MinWidth(0), s.When(speaks, s.MinWidth(s.Percent(agentSaidLeast))), s.Grow(1), s.Shrink(targetYields), look).Children(func() {
		ui.DynamicOn(func() string { return facts.Get().said }, func(said string) {
			ink := colors.text2
			if ui.Untrack(facts.Get).told {
				ink = colors.text
			}
			ui.Text(said).Style(small, s.TextColor(ink), fresh())
		})
	})
	ui.Row().Style(kept).Children(func() { a.agentTime(facts, small) })
	stands = true
}

// agentSaidLeast is the least of the card that the sentence keeps beside a long name,
// in percent. A card with no sentence leaves the room to the name.
const agentSaidLeast = 22

// agentMark builds the mark of a state. That of one that works moves.
func agentMark(now agentState, fresh s.Attr) {
	size := s.Of(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true))
	if now == agentWorking {
		ui.Box().Style(size, fresh).Draw(motionWorking.draw)
		return
	}
	ui.Icon(agentSigns[now].mark).Style(size, s.TextColor(agentSigns[now].ink), fresh)
}

// agentTime builds how long the sub-agent has worked, which counts while it does.
func (a *App) agentTime(facts *ui.Memo[agentFacts], look s.Attr) {
	time_ := s.Of(look, s.TextColor(colors.text2), s.NoShrink(true), s.FontFeatures("tnum"))
	since := func() time.Time { return facts.Get().since }
	ui.Show(func() bool { return !since().IsZero() }, func() {
		ui.Text(a.now.ticking(since)).Style(time_)
	}, func() {
		ui.Text(func() string {
			if f := facts.Get(); !f.state.goes() {
				return seconds(f.took)
			}
			return ""
		}).Style(time_)
	})
}

// agentMenu gives the card its menu: to open the sub-agent, to pause, resume or stop
// one that works, and to copy what it was asked and what it answered.
func (a *App) agentMenu(card ui.Element, item string, call *timeline.Item, facts *ui.Memo[agentFacts]) {
	c := ui.Current()
	a.popups.contextMenu(card, func(m *letterMenu) {
		f := ui.Untrack(facts.Get)
		m.Item("Open", ui.KeyO).Disabled(f.id == "").OnClick(func() { a.openAgent(f.id, item) })
		a.controlItems(m, f)
		if args := call.Tool.Args; len(args) > 0 {
			m.Item("Copy input", ui.KeyI).OnClick(func() { c.WriteClipboard(string(args)) })
		}
		if output := toolOutput(call); output != "" {
			m.Item("Copy output", ui.KeyU).OnClick(func() { c.WriteClipboard(output) })
		}
	})
}

// pauseItem adds the entry that pauses a sub-agent.
func (a *App) pauseItem(m *letterMenu, id string) {
	m.Item("Pause", ui.KeyP).OnClick(func() {
		a.tellAgent("The sub-agent could not be paused", func(daemon Backend, ctx context.Context) error { return daemon.Pause(ctx, id) })
	})
}

// resumeItem adds the entry that lets a paused sub-agent go on.
func (a *App) resumeItem(m *letterMenu, id string) {
	m.Item("Resume", ui.KeyR).OnClick(func() {
		a.tellAgent("The sub-agent could not go on", func(daemon Backend, ctx context.Context) error { return daemon.Resume(ctx, id) })
	})
}

// controlItems adds what a person can have a sub-agent do that is at work.
func (a *App) controlItems(m *letterMenu, f agentFacts) {
	if f.id == "" || !f.state.goes() {
		return
	}
	if f.state == agentPaused {
		a.resumeItem(m, f.id)
	} else {
		a.pauseItem(m, f.id)
	}
	m.Item("Stop", ui.KeyS).OnClick(func() { a.stopAgent(f.id) })
}

// stopAgent stops the Run of a sub-agent.
func (a *App) stopAgent(id string) {
	a.tellAgent("The sub-agent could not be stopped", func(daemon Backend, ctx context.Context) error { return daemon.Abort(ctx, id) })
}

// tellAgent has the Daemon act on a sub-agent, and says over the composer when it
// does not.
func (a *App) tellAgent(failed string, act func(daemon Backend, ctx context.Context) error) {
	tell(a.daemon, act, func(err error) {
		if err != nil {
			a.problem.Set(problemOf(failed, err))
		}
	})
}
