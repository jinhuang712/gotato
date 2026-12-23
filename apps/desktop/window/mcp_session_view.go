package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The measures of the MCP page of a conversation, in points.
const (
	mcpUseColumn = 86
	mcpUseRow    = 50
	mcpUseDot    = 8
	mcpUseLead   = 18
	mcpUseLift   = 13
	mcpUseSwitch = switchWidth + rowGap + gapLoose
	// mcpWithProcess and mcpWithCalls are the widths of the page from which it
	// has room for the columns of the process and of the calls.
	mcpWithProcess = 500
	mcpWithCalls   = 400
)

func (a *App) mcpSessionPage(cv *conversation) {
	v := &mcpSession{
		kit: a.kit, daemon: a.daemon, changed: a.mcp.changed, picker: &a.picker, manage: func() { a.openSettings(pageMCP) },
		cv: cv, list: ownServersOf(a.daemon, cv), tab: ui.NewSignal(mcpTabServers),
	}
	v.uses = ui.NewMemoFunc(func() mcpUses {
		return mcpUsesOf(v.list.Get(), cv.state().Contents().Parts, cv.state().Items())
	}, nil)
	v.follow()
	pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
		page := ui.Column().Style(inspectionColumn, s.Gap(0))
		size := page.Size()
		v.width = func() float32 { return size.Get().Width - 2*inspectionPad }
		page.Children(v.page)
	})
}

func (v *mcpSession) page() {
	for _, wrong := range []*ui.Signal[string]{v.list.refusal, v.list.problem} {
		ui.Show(func() bool { return wrong.Get() != "" }, func() {
			ui.Text(wrong.Get).Style(s.FontSize(sizeCaption), s.TextColor(v.look.bad), s.Margin(0, 0, gapLoose, 0))
		})
	}
	ui.Show(v.list.heard, func() {
		v.head()
		v.tabs()
		ui.DynamicOn(v.tab.Get, func(tab int) {
			if tab == mcpTabTools {
				v.rows(func() []mcpLine { return toolLines(v.list.Get(), v.uses.Get()) })
				return
			}
			v.rows(func() []mcpLine { return serverLines(v.list.Get(), v.uses.Get()) })
			ui.Row().Style(s.Margin(gapLoose, 0, 0, -gapLoose), s.NoShrink(true)).Children(func() {
				v.textButton("mcp-manage", "Manage in Settings", iconSettings, nil).OnClick(v.manage)
			})
		})
	}, func() {
		ui.Show(func() bool { return v.list.problem.Get() == "" }, func() { v.label("Loading") })
	})
}

// head is what all servers take, and on the servers' list how they part it.
// The bar keeps its room on the tools' list, so that the tabs stay in place.
func (v *mcpSession) head() {
	ui.Column().Style(s.Gap(cardPadY), s.NoShrink(true), s.Margin(0, 0, inspectionGap, 0)).Children(func() {
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.Text(func() string { return fineThousands(v.uses.Get().total) }).Style(s.FontSize(contextFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))
			quiet := s.Of(s.FontSize(headingSize), s.TextColor(v.look.text2))
			ui.Text("tokens").Style(quiet)
			ui.Spacer()
			ui.Text(func() string {
				window := v.picker.windowTokens()
				if window <= 0 {
					return ""
				}
				return fineShare(float64(v.uses.Get().total)/float64(window)) + " of context"
			}).Style(quiet)
		})
		ui.Row().Style(s.Height(contextBar), s.Radius(partsRound), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
			ui.Show(func() bool { return v.tab.Get() == mcpTabServers }, v.bar)
		})
	})
}

func (v *mcpSession) bar() {
	type piece struct {
		name          string
		tokens, color int
	}
	pieces := ui.NewMemoFunc(func() []piece {
		uses := v.uses.Get()
		var out []piece
		for _, name := range sortedNames(uses.servers) {
			if use := uses.servers[name]; use.tokens > 0 {
				out = append(out, piece{name, use.tokens, use.color})
			}
		}
		slices.SortStableFunc(out, func(a, b piece) int { return b.tokens - a.tokens })
		return out
	}, slices.Equal)
	ui.Dynamic(func() {
		if len(pieces.Get()) == 0 {
			ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(v.look.fill2))
		}
		for _, p := range pieces.Get() {
			ui.Box().Key(p.name).Tooltip(p.name+" · "+tokensText(p.tokens)).
				Style(s.Width(0), s.Grow(float32(p.tokens)), s.Height(s.Fill), s.Background(v.serverInk(p.color)))
		}
	})
}

// serverInk is the color of a server by its place. Past the colors there are,
// servers share a gray and are told apart by their names.
func (v *mcpSession) serverInk(place int) s.Color {
	order := [...]partKind{partConversation, partTools, partSegments, partResults, partNotices, partInstructions}
	if place >= len(order) {
		return v.look.muted
	}
	return partSigns[order[place]].ink
}

// rows builds a list, each row under a key that outlives a change of its
// numbers or its place.
func (v *mcpSession) rows(read func() []mcpLine) {
	lines := ui.NewMemoFunc(read, slices.Equal)
	keys := func() []string {
		var out []string
		for _, line := range lines.Get() {
			out = append(out, line.key)
		}
		return out
	}
	ui.For(keys, func(k string) string { return k }, func(k string) {
		line := ui.NewMemo(func() mcpLine {
			for _, l := range lines.Get() {
				if l.key == k {
					return l
				}
			}
			return mcpLine{}
		})
		v.row(line)
	})
}

func (v *mcpSession) row(line *ui.Memo[mcpLine]) {
	ui.Row().Style(s.Height(mcpUseRow), s.Margin(0, 0, gapLoose, 0), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(func() mcpLine {
			// The switch has a place of its own and moves without a rebuild.
			l := line.Get()
			l.on, l.fixed = false, false
			return l
		}, v.facts)
		ui.Show(func() bool { return v.tab.Get() == mcpTabServers }, func() { v.power(line) })
	})
}

// facts are the parts of a row that say something.
func (v *mcpSession) facts(l mcpLine) {
	ink, under, dot := v.look.text, v.look.muted, v.serverInk(l.color)
	switch l.state {
	case contract.MCPStateFailed:
		under, dot = v.look.bad, v.look.bad
	case contract.MCPStateOff:
		ink = v.look.muted
		if !l.counted {
			dot = v.look.fill2
		}
	}
	ui.Row().Style(s.Width(mcpUseLead), s.Height(mcpUseRow), s.Padding(mcpUseLift, 0, 0, 0), s.Align(s.Start), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(mcpUseDot), s.Height(mcpUseDot), s.Radius(mcpUseDot/2), s.Background(dot))
	})
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Tooltip(l.tip).Children(func() {
		ui.Text(l.name).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true)).TruncateMiddle()
		if l.under != "" {
			ui.Text(l.under).Style(s.FontSize(sizeCaption), s.TextColor(under), s.SingleLine(true))
		}
	})
	v.pair(l.context)
	ui.Show(v.showsCalls, func() { v.pair(l.calls) })
	ui.Show(func() bool { return v.tab.Get() == mcpTabServers && v.showsProcess() }, func() { v.pair(l.process) })
}

// pair is a column's two lines, the second quiet, or one quiet line.
func (v *mcpSession) pair(lines [2]string) {
	ui.Column().Style(s.Width(mcpUseColumn), s.NoShrink(true), s.Align(s.End), s.Gap(1)).Children(func() {
		if lines[0] == "" {
			return
		}
		ink := v.look.text
		if lines[1] == "" {
			ink = v.look.muted
		}
		v.figures(lines[0], ink).Style(s.FontSize(sizeUI))
		if lines[1] != "" {
			v.figures(lines[1], v.look.muted)
		}
	})
}

func (v *mcpSession) power(line *ui.Memo[mcpLine]) {
	name := line.Peek().name
	on := ui.NewSignal(line.Peek().on)
	ui.Watch(func() bool { return line.Get().on }, func(now, _ bool) { on.Set(now) })
	ui.Watch(on.Get, func(now, _ bool) {
		if now != line.Peek().on {
			v.turn(name, now)
		}
	})
	v.onOff("mcp-power-"+name, on, name+" in this conversation").Disabled(func() bool { return line.Get().fixed }).
		Tooltip(func() string {
			if line.Get().fixed {
				return "Turn it on in Settings"
			}
			return "For this conversation"
		}).Style(s.Margin(0, 0, 0, rowGap+gapLoose))
}

func (v *mcpSession) showsCalls() bool   { return v.width() >= mcpWithCalls }
func (v *mcpSession) showsProcess() bool { return v.width() >= mcpWithProcess }

// tabs switch the list, and name its columns.
func (v *mcpSession) tabs() {
	name := func(text string) ui.Element {
		return v.cell(text, mcpUseColumn, v.look.muted).Style(s.FontSize(sizeCaption))
	}
	ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, 2*gapLoose, 0), s.NoShrink(true)).Children(func() {
		seg := v.segmentFrame(v.tab)
		seg.Group.Style(s.Width(mcpSegmentWidth)).Label("Show").Children(func() {
			for i, title := range []string{"Servers", "Tools"} {
				v.segment(seg.Segment(), "mcp-tab", title, func() bool { return v.tab.Get() == i })
			}
		})
		ui.Spacer()
		name("Share").Tooltip("Of the context that all MCP servers take")
		ui.Show(v.showsCalls, func() { name("Calls") })
		ui.Show(func() bool { return v.tab.Get() == mcpTabServers }, func() {
			ui.Show(v.showsProcess, func() { name("Process") })
			ui.Box().Style(s.Width(mcpUseSwitch), s.NoShrink(true))
		})
	})
}
