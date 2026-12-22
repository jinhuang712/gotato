package window

import (
	"context"
	"slices"
	"time"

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

// mcpEvery is how often an open page reads what the servers' processes take.
const mcpEvery = 2 * time.Second

// mcpTabServers and mcpTabTools are the two lists of the page.
const (
	mcpTabServers = iota
	mcpTabTools
)

// mcpSession is the MCP page of one conversation: what each server takes of
// it, and a switch that counts for it alone.
type mcpSession struct {
	a  *App
	cv *conversation
	// list is the servers as the Daemon last gave them for the conversation,
	// nil before it did.
	list    *ui.Signal[[]contract.SessionMCPServer]
	uses    *ui.Memo[mcpUses]
	tab     *ui.Signal[int]
	problem *ui.Signal[string]
	// reading numbers the reads and the changes, so that the answer of an
	// older one does not replace a newer. changing counts the changes that have
	// no answer yet: no read starts meanwhile, since each answers with the list.
	reading  uint64
	changing int
	width    func() float32
}

func (a *App) mcpSessionPage(cv *conversation) {
	v := &mcpSession{
		a: a, cv: cv, list: ui.NewSignalFunc(cv.servers, nil),
		tab: ui.NewSignal(mcpTabServers), problem: ui.NewSignal(""),
	}
	v.uses = ui.NewMemoFunc(func() mcpUses {
		cv.historyRevision()
		return mcpUsesOf(v.list.Get(), cv.history.parts, cv.state().Items())
	}, nil)
	v.follow()
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		page := ui.Column().Style(inspectionColumn, s.Gap(0))
		size := page.Size()
		v.width = func() float32 { return size.Get().Width - 2*contextPad }
		page.Children(v.page)
	})
}

// follow reads the servers now, at every notice of a change, and every
// mcpEvery while the page is open.
func (v *mcpSession) follow() {
	if v.a.cfg.Backend == nil {
		return
	}
	ctx, stop := context.WithCancel(v.a.ctx)
	ui.OnCleanup(stop)
	ui.Watch(func() uint64 { return v.a.mcp.changed.Get() }, func(uint64, uint64) { v.read(ctx) })
	go func() {
		tick := time.NewTicker(mcpEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				v.a.cfg.Post(func() {
					if ctx.Err() == nil {
						v.read(ctx)
					}
				})
			}
		}
	}()
}

func (v *mcpSession) read(ctx context.Context) {
	if v.changing > 0 {
		return
	}
	v.ask(ctx, "Could not load the MCP servers", func() ([]contract.SessionMCPServer, error) {
		return v.a.cfg.Backend.SessionMCPServers(ctx, v.cv.id)
	})
}

// turn turns a server on or off for this conversation. The switch moves at
// once and goes back when the Daemon refuses.
func (v *mcpSession) turn(name string, on bool) {
	servers := slices.Clone(v.list.Peek())
	for i := range servers {
		if servers[i].Name == name {
			servers[i].Off = !on
		}
	}
	before := v.list.Peek()
	v.list.Set(servers)
	ctx := v.a.ctx
	v.changing++
	v.ask(ctx, "The server could not be changed", func() ([]contract.SessionMCPServer, error) {
		defer v.a.cfg.Post(func() { v.changing-- })
		answer, err := v.a.cfg.Backend.SetSessionMCPServer(ctx, v.cv.id, contract.SetSessionMCPServer{Name: name, Off: !on})
		if err != nil {
			return before, err
		}
		return answer, nil
	})
}

// ask runs one call off the UI thread and shows its list, and what went wrong.
func (v *mcpSession) ask(ctx context.Context, failed string, call func() ([]contract.SessionMCPServer, error)) {
	v.reading++
	reading := v.reading
	go func() {
		list, err := call()
		v.a.cfg.Post(func() {
			// [CONCURRENCY] a read begun before a change can answer after it.
			if ctx.Err() != nil || reading != v.reading {
				return
			}
			if list != nil {
				v.cv.servers = list
				v.list.Set(list)
			}
			if err != nil {
				v.problem.Set(problemOf(failed, err))
				return
			}
			v.problem.Set("")
		})
	}()
}

func (v *mcpSession) page() {
	a := v.a
	ui.Show(func() bool { return v.problem.Get() != "" }, func() {
		ui.Text(v.problem.Get).Style(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.Margin(0, 0, gapLoose, 0))
	})
	ui.Show(func() bool { return v.list.Get() != nil }, func() {
		v.head()
		v.tabs()
		ui.DynamicOn(v.tab.Get, func(tab int) {
			if tab == mcpTabTools {
				v.rows(func() []mcpLine { return toolLines(v.list.Get(), v.uses.Get()) }, func(l mcpLine) string { return l.why })
				return
			}
			v.rows(func() []mcpLine { return serverLines(v.list.Get(), v.uses.Get()) }, func(l mcpLine) string { return l.name })
			ui.Row().Style(s.Margin(gapLoose, 0, 0, -gapLoose), s.NoShrink(true)).Children(func() {
				a.textButton("mcp-manage", "Manage in Settings", iconSettings, nil).OnClick(a.openMCPSettings)
			})
		})
	}, func() {
		ui.Show(func() bool { return v.problem.Get() == "" }, func() { a.label("Loading") })
	})
}

// head is what all servers take, and on the servers' list how they part it.
// The bar keeps its room on the tools' list, so that the tabs stay in place.
func (v *mcpSession) head() {
	a := v.a
	ui.Column().Style(s.Gap(cardPadY), s.NoShrink(true), s.Margin(0, 0, contextGap, 0)).Children(func() {
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.Text(func() string { return contextNumber(v.uses.Get().total) }).Style(s.FontSize(contextFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))
			quiet := s.Of(s.FontSize(contextHeadingSize), s.TextColor(a.look.text2))
			ui.Text("tokens").Style(quiet)
			ui.Spacer()
			ui.Text(func() string {
				window := a.windowTokens()
				if window <= 0 {
					return ""
				}
				return shareText(float64(v.uses.Get().total)/float64(window)) + " of context"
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
			ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(v.a.look.fill2))
		}
		for _, p := range pieces.Get() {
			ui.Box().Key(p.name).Tooltip(p.name+" · "+tokensText(p.tokens)).
				Style(s.Width(0), s.Grow(float32(p.tokens)), s.Height(s.Fill), s.Background(v.a.serverInk(p.color)))
		}
	})
}

// serverInk is the color of a server by its place. Past the colors there are,
// servers share a gray and are told apart by their names.
func (a *App) serverInk(place int) s.Color {
	order := [...]int{partConversation, partTools, partSegments, partResults, partNotices, partInstructions}
	if place >= len(order) {
		return a.look.muted
	}
	return a.look.parts[order[place]]
}

func (v *mcpSession) showsCalls() bool   { return v.width() >= mcpWithCalls }
func (v *mcpSession) showsProcess() bool { return v.width() >= mcpWithProcess }

// tabs switch the list, and name its columns.
func (v *mcpSession) tabs() {
	a := v.a
	name := func(text string) { a.cell(text, mcpUseColumn, a.look.muted).Style(s.FontSize(sizeCaption)) }
	ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, 2*gapLoose, 0), s.NoShrink(true)).Children(func() {
		seg := ui.SegmentedBase(v.tab)
		seg.Group.Style(s.Width(mcpSegmentWidth), s.Padding(2), s.Radius(radiusPick+2), s.Background(a.look.fill)).Label("Show").Children(func() {
			for i, title := range []string{"Servers", "Tools"} {
				a.segment(seg.Segment(), "mcp-tab", title, func() bool { return v.tab.Get() == i })
			}
		})
		ui.Spacer()
		name("Context")
		ui.Show(v.showsCalls, func() { name("Calls") })
		ui.Show(func() bool { return v.tab.Get() == mcpTabServers }, func() {
			ui.Show(v.showsProcess, func() { name("Process") })
			ui.Box().Style(s.Width(mcpUseSwitch), s.NoShrink(true))
		})
	})
}

// rows builds a list, each row under a key that outlives a change of its
// numbers or its place.
func (v *mcpSession) rows(read func() []mcpLine, key func(mcpLine) string) {
	lines := ui.NewMemoFunc(read, slices.Equal)
	keys := func() []string {
		var out []string
		for _, line := range lines.Get() {
			out = append(out, key(line))
		}
		return out
	}
	ui.For(keys, func(k string) string { return k }, func(k string) {
		line := ui.NewMemo(func() mcpLine {
			for _, l := range lines.Get() {
				if key(l) == k {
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
	a := v.a
	ink, under, dot := a.look.text, a.look.muted, a.serverInk(l.color)
	switch l.tone {
	case mcpToneFailed:
		under, dot = a.look.bad, a.look.bad
	case mcpToneOff:
		ink = a.look.muted
		if l.context[0] == "" {
			dot = a.look.fill2
		}
	}
	ui.Row().Style(s.Width(mcpUseLead), s.Height(mcpUseRow), s.Padding(mcpUseLift, 0, 0, 0), s.Align(s.Start), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(mcpUseDot), s.Height(mcpUseDot), s.Radius(mcpUseDot/2), s.Background(dot))
	})
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Tooltip(l.why).Children(func() {
		ui.Text(l.name).Style(s.FontSize(sizeUI), s.TextColor(ink), s.SingleLine(true)).TruncateMiddle()
		if l.under != "" {
			ui.Text(l.under).Style(s.FontSize(sizeCaption), s.TextColor(under), s.SingleLine(true))
		}
	})
	a.pair(l.context)
	ui.Show(v.showsCalls, func() { a.pair(l.calls) })
	ui.Show(func() bool { return v.tab.Get() == mcpTabServers && v.showsProcess() }, func() { a.pair(l.process) })
}

// pair is a column's two lines, the second quiet, or one quiet line.
func (a *App) pair(lines [2]string) {
	ui.Column().Style(s.Width(mcpUseColumn), s.NoShrink(true), s.Align(s.End), s.Gap(1)).Children(func() {
		if lines[0] == "" {
			return
		}
		ink := a.look.text
		if lines[1] == "" {
			ink = a.look.muted
		}
		a.figures(lines[0], ink).Style(s.FontSize(sizeUI))
		if lines[1] != "" {
			a.figures(lines[1], a.look.muted)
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
	v.a.onOff("mcp-power-"+name, on, name+" in this conversation").Disabled(func() bool { return line.Get().fixed }).
		Tooltip(func() string {
			if line.Get().fixed {
				return "Turn it on in Settings"
			}
			return "For this conversation"
		}).Style(s.Margin(0, 0, 0, rowGap+gapLoose))
}

// openMCPSettings goes to what holds for every conversation: the servers that
// are bound and how each is connected.
func (a *App) openMCPSettings() {
	a.settingsPage.Set(pageMCP)
	a.ToggleSettings()
}
