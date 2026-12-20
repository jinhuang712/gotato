package window

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpView shares the Daemon's last listing between Overview and Settings.
type mcpView struct {
	list               *ui.Signal[contract.MCPServerList]
	usage              *ui.Signal[bool]
	by                 *ui.Signal[int]
	busy               *ui.Signal[map[string]bool]
	problem, loadError *ui.Signal[string]
	reading            uint64
}

func newMCPView() mcpView {
	return mcpView{
		list:      ui.NewSignalFunc(contract.MCPServerList{}, nil),
		usage:     ui.NewSignal(false),
		by:        ui.NewSignal(0),
		busy:      ui.NewSignalFunc(map[string]bool{}, nil),
		problem:   ui.NewSignal(""),
		loadError: ui.NewSignal(""),
	}
}

func (a *App) mcpVisible() bool {
	if a.settingsShown.Peek() {
		return a.settingsPage.Peek() == pageMCP
	}
	return a.overviewShown.Peek() || a.prefs.Peek().card(cardMCP).Place == placeComposer
}

// reloadMCP reads the shared pool without starting any servers.
func (a *App) reloadMCP() {
	if a.cfg.Backend == nil {
		return
	}
	v := &a.mcp
	v.reading++
	read := v.reading
	go func() {
		list, err := a.cfg.Backend.MCPServers(a.ctx)
		a.cfg.Post(func() {
			// [CONCURRENCY] a read begun before a change can finish after its refresh.
			if read != v.reading {
				return
			}
			if err != nil {
				v.loadError.Set(problemOf("Could not load MCP servers", err))
				return
			}
			v.loadError.Set("")
			v.list.Set(list)
		})
	}()
}

// mcpAction is the only write from Settings. Retry and starting an idle
// server just check the connection, leaving the file untouched.
func (a *App) mcpAction(server contract.MCPServerInfo, target contract.MCPState) {
	v := &a.mcp
	v.problem.Set("")
	v.busy.Peek()[server.Name] = true
	v.busy.Notify()
	go func() {
		info, problem := a.changeConnection(a.ctx, server, target)
		a.cfg.Post(func() {
			delete(v.busy.Peek(), server.Name)
			v.busy.Notify()
			if problem != "" {
				v.problem.Set(problem)
			}
			// The reply can be the last good snapshot when the next read fails.
			servers := v.list.Peek().Servers
			for i, s := range servers {
				if s.Name == info.Name {
					servers[i] = info
					v.list.Notify()
					break
				}
			}
			a.reloadMCP()
		})
	}()
}

func (a *App) changeConnection(ctx context.Context, server contract.MCPServerInfo, target contract.MCPState) (contract.MCPServerInfo, string) {
	var saved contract.MCPServerInfo
	off := target == contract.MCPStateOff
	if off || server.Disabled {
		info, err := a.cfg.Backend.ChangeMCPServer(ctx, server.Name, contract.ChangeMCPServer{Disabled: &off})
		if err != nil {
			return saved, problemOf("The server could not be changed", err)
		}
		if off || info.Disabled {
			return info, ""
		}
		saved = info
	}
	info, err := a.cfg.Backend.CheckMCPServer(ctx, server.Name)
	// [FAILURE-CLASS] enabling the server may already have succeeded.
	if err != nil {
		return saved, problemOf("Could not connect to "+server.Name, err)
	}
	return info, ""
}

const (
	mcpAsk    = "Set up with agent"
	mcpColumn = 82
	mcpButton = 110
	mcpRow    = 54
	mcpTile   = 26
	mcpDot    = 6
)

var (
	iconServer   = icon(`<rect x="2" y="2.2" width="12" height="4.5" rx="1"/><rect x="2" y="9.3" width="12" height="4.5" rx="1"/><path d="M4.2 4.5h.7M4.2 11.5h.7"/>`)
	iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)
	iconPower    = icon(`<path d="M8 2v6M4.4 4.1a5.5 5.5 0 1 0 7.2 0"/>`)
)

// mcpPage keeps setup and diagnostics outside the list of connections.
func (a *App) mcpPage() {
	a.pageTitle(pageMCP)
	ui.Box().Style(s.Height(settingsTitleGap))
	a.mcpProblems()
	ui.Dynamic(func() {
		servers := a.mcp.list.Get().Servers
		if len(servers) == 0 {
			a.settingsBlock("empty", func() {
				ui.Row().Style(s.Height(mcpRow), s.Align(s.Center)).Children(func() {
					ui.Text("No servers configured").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Grow(1))
					a.mcpAskRow()
				})
			})
			return
		}
		a.mcpHead()
		a.settingsBlock("servers", func() {
			for _, server := range servers {
				a.mcpRow(server)
			}
		})
		ui.Row().Style(s.Margin(gapLoose, 0, 0, 0)).Children(a.mcpAskRow)
	})
}

func (a *App) mcpHead() {
	ui.Row().Style(s.Padding(0, rowEnd, gapTight, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		a.figures("Server", a.look.text2).Style(s.Grow(1))
		for _, name := range []string{"Tools", "Enabled"} {
			a.figures(name, a.look.text2).Style(s.Width(mcpColumn), s.TextAlign(s.Center))
		}
		a.figures("Connection", a.look.text2).Style(s.Width(mcpButton), s.Margin(0, 0, 0, controlHeight), s.TextAlign(s.Center))
	})
}

func (a *App) mcpAskRow() {
	a.textButton("mcp-ask", mcpAsk, iconCompose, nil).OnClick(a.askForMCP)
}

func (a *App) mcpRow(server contract.MCPServerInfo) {
	ui.Row().Key(server.Name).Style(s.Height(mcpRow), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(mcpTile), s.Height(mcpTile), s.NoShrink(true), s.Background(a.look.canvas), s.Radius(radiusPanel), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			a.mark(iconServer, a.look.text2, iconSize)
		})
		ink := a.look.text
		if server.Disabled {
			ink = a.look.text2
		}
		name := ui.Text(server.Name).Tooltip(server.Name).Style(s.FontSize(sizeUI), stressed, s.TextColor(ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		name.TruncateMiddle()
		enabled, _ := mcpToolTotals(server)
		for _, count := range []int{len(server.Tools), enabled} {
			value := strconv.Itoa(count)
			if server.State != contract.MCPStateConnected && len(server.Tools) == 0 {
				value = "—"
			}
			a.figures(value, ink).Style(s.Width(mcpColumn), s.TextAlign(s.Center), s.FontSize(sizeUI))
		}
		a.mcpConnection(server)
	})
}

func mcpControl(server contract.MCPServerInfo) (label, hint string, target contract.MCPState) {
	switch server.State {
	case contract.MCPStateConnected:
		return "Disconnect", "", contract.MCPStateOff
	case contract.MCPStateFailed:
		return "Retry", mcpFailure(server), contract.MCPStateConnected
	case contract.MCPStateIdle:
		return "Connect", "Not connected", contract.MCPStateConnected
	default:
		return "Connect", "", contract.MCPStateConnected
	}
}

func (a *App) mcpConnection(server contract.MCPServerInfo) {
	action, hint, target := mcpControl(server)
	disabled := func() bool { return a.mcp.busy.Get()[server.Name] }
	a.mcpPower(server, disabled)
	hover := ui.NewSignal(false)
	label := action + " " + server.Name
	ui.ButtonBase().Key("connect-"+server.Name).Label(label).Tooltip(orDefault(hint, label)).
		Disabled(disabled).OnHover(hover.Set).OnClick(func() { a.mcpAction(server, target) }).
		Style(s.Width(mcpButton), s.Height(controlHeight), s.NoShrink(true), s.Radius(radiusPanel), s.Background(a.look.raised),
			s.Shadow(s.BoxShadow{Spread: hairline, Color: a.look.line2}), s.Hover(s.Background(a.look.fill2)), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() {
			ui.Row().Style(s.Gap(gapTight), s.Align(s.Center)).Children(func() {
				a.mcpConnectionMark(server.State)
				a.figuresOf(func() string {
					if disabled() {
						return "Working…"
					}
					if server.State == contract.MCPStateConnected && !hover.Get() {
						return "Connected"
					}
					return action
				}, a.look.text)
			})
		})
}

// An idle or failed server is still enabled. Offer the same way to
// switch it off without connecting first.
func (a *App) mcpPower(server contract.MCPServerInfo, disabled func() bool) {
	if server.State == contract.MCPStateFailed || server.State == contract.MCPStateIdle {
		a.iconButton("off-"+server.Name, iconPower, "Disable "+server.Name).
			Style(s.Margin(0, -rowGap, 0, 0)).Disabled(disabled).OnClick(func() { a.mcpAction(server, contract.MCPStateOff) })
	} else {
		ui.Box().Style(s.Width(controlHeight), s.NoShrink(true), s.Margin(0, -rowGap, 0, 0))
	}
}

func (a *App) mcpConnectionMark(state contract.MCPState) {
	switch state {
	case contract.MCPStateConnected:
		ui.Box().Style(s.Width(mcpDot), s.Height(mcpDot), s.Radius(mcpDot/2), s.Background(a.look.ok))
	case contract.MCPStateFailed:
		a.mark(iconReconnect, a.look.bad, iconSize)
	case contract.MCPStateIdle:
		a.mark(iconToolOther, a.look.text2, iconSize)
	default:
		a.mark(iconPower, a.look.text2, iconSize)
	}
}

// askForMCP opens a new conversation whose composer asks the Agent to set up
// an MCP server, and names the file the servers are listed in.
func (a *App) askForMCP() {
	a.startNew()
	a.draft.Set(mcpDraft(a.mcpFile()))
}

// mcpFile is the path of the file the servers are listed in: the one the
// Daemon names, else the one in the configuration folder.
func (a *App) mcpFile() string {
	return orDefault(a.mcp.list.Peek().Path, filepath.Join(a.globalDir(), contract.MCPFile))
}

// mcpDraft is what asking the Agent writes in a new conversation's composer.
func mcpDraft(file string) string {
	return "Help me set up or change an MCP server in " + file + ". Ask what I want to connect or change first."
}

// mcpProblems builds what the last call could not do, and what is wrong in
// the file, in red.
func (a *App) mcpProblems() {
	v := &a.mcp
	bad := s.Of(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	for _, problem := range []*ui.Signal[string]{v.loadError, v.problem} {
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(bad) })
	}
	ui.For(func() []string { return v.list.Get().Problems }, func(problem string) string { return problem }, func(problem string) {
		ui.Text(problem).Style(bad)
	})
}

// mcpFailure is why a server failed, without its own name before it, and with
// a capital.
func mcpFailure(server contract.MCPServerInfo) string {
	return capitalized(orDefault(strings.TrimPrefix(server.Error, "mcp "+server.Name+": "), "Could not connect"))
}

// capitalized is text with its first letter in upper case.
func capitalized(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(r)) + text[size:]
}
