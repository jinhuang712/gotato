package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
		kit: a.kit, daemon: a.daemon, changed: a.mcp.changed, picker: &a.picker, manage: a.openMCPSettings,
		cv: cv, list: ui.NewSignalFunc(cv.servers, nil),
		tab: ui.NewSignal(mcpTabServers), problem: ui.NewSignal(""), refusal: ui.NewSignal(""),
	}
	v.uses = ui.NewMemoFunc(func() mcpUses {
		cv.historyRevision()
		return mcpUsesOf(v.list.Get(), cv.history.parts, cv.state().Items())
	}, nil)
	v.follow()
	pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
		page := ui.Column().Style(inspectionColumn, s.Gap(0))
		size := page.Size()
		v.width = func() float32 { return size.Get().Width - 2*contextPad }
		page.Children(v.page)
	})
}

func (v *mcpSession) page() {
	for _, wrong := range []*ui.Signal[string]{v.refusal, v.problem} {
		ui.Show(func() bool { return wrong.Get() != "" }, func() {
			ui.Text(wrong.Get).Style(s.FontSize(sizeCaption), s.TextColor(v.look.bad), s.Margin(0, 0, gapLoose, 0))
		})
	}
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
				v.textButton("mcp-manage", "Manage in Settings", iconSettings, nil).OnClick(v.manage)
			})
		})
	}, func() {
		ui.Show(func() bool { return v.problem.Get() == "" }, func() { v.label("Loading") })
	})
}

// head is what all servers take, and on the servers' list how they part it.
// The bar keeps its room on the tools' list, so that the tabs stay in place.
func (v *mcpSession) head() {
	ui.Column().Style(s.Gap(cardPadY), s.NoShrink(true), s.Margin(0, 0, contextGap, 0)).Children(func() {
		ui.Row().Style(s.Gap(gapTight)).Children(func() {
			ui.Text(func() string { return contextNumber(v.uses.Get().total) }).Style(s.FontSize(contextFigure), s.FontWeight(weightMedium), s.FontFeatures("tnum"))
			quiet := s.Of(s.FontSize(contextHeadingSize), s.TextColor(v.look.text2))
			ui.Text("tokens").Style(quiet)
			ui.Spacer()
			ui.Text(func() string {
				window := v.picker.windowTokens()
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
	order := [...]int{partConversation, partTools, partSegments, partResults, partNotices, partInstructions}
	if place >= len(order) {
		return v.look.muted
	}
	return v.look.parts[order[place]]
}

// openMCPSettings goes to what holds for every conversation: the servers that
// are bound and how each is connected.
func (a *App) openMCPSettings() {
	a.panes.settingsPage.Set(pageMCP)
	a.ToggleSettings()
}
