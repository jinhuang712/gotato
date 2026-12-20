package window

import (
	"context"
	"fmt"
	"path/filepath"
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
	busy               *ui.Signal[map[string]contract.MCPState]
	problem, loadError *ui.Signal[string]
	reading            uint64
}

func newMCPView() mcpView {
	return mcpView{
		list:      ui.NewSignalFunc(contract.MCPServerList{}, nil),
		usage:     ui.NewSignal(false),
		by:        ui.NewSignal(0),
		busy:      ui.NewSignalFunc(map[string]contract.MCPState{}, nil),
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
	v.busy.Peek()[server.Name] = target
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
	mcpAsk       = "Set up with agent"
	mcpRowHeight = 58
	mcpDot       = 6
)

var (
	iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)
	iconPower    = icon(`<path d="M8 2v6M4.4 4.1a5.5 5.5 0 1 0 7.2 0"/>`)
)

// mcpPage groups the connections separately from the actions for the list.
func (a *App) mcpPage() {
	a.pageTitle(pageMCP)
	a.mcpProblems()
	ui.Column().Style(s.Margin(settingsRowInset, 0, 0, 0), s.Gap(settingsGroupGap)).Children(func() {
		ui.Dynamic(func() {
			list := a.mcp.list.Get()
			if len(list.Servers) == 0 {
				a.settingsBlock("empty", func() {
					ui.Row().Style(s.Height(askRowHeight), s.Align(s.Center)).Children(func() {
						ui.Text("No servers configured").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.Grow(1))
						a.textButton("mcp-ask", mcpAsk, iconCompose, nil).OnClick(a.askForMCP)
					})
				})
				return
			}
			a.settingsBlock("servers", func() {
				for _, server := range list.Servers {
					a.mcpRow(server)
				}
			})
			a.mcpActions(list)
		})
	})
}

func (a *App) mcpActions(list contract.MCPServerList) {
	a.plainBlock("mcp-actions", func() {
		a.settingsAction("mcp-usage", iconMCPUsage, "Context usage", func() { a.mcp.usage.Set(true) }, func() {
			a.figures(mcpTokenLabel(estimateMCP(list).total), a.look.text2)
			a.mark(iconRight, a.look.muted, noteIcon)
		})
		a.askButton("mcp-ask", iconCompose, mcpAsk, a.askForMCP)
	})
}

// mcpRow keeps the second line for the enabled count or the reason there
// is no live count. The connection control stays in the same place.
func (a *App) mcpRow(server contract.MCPServerInfo) {
	ui.Row().Key(server.Name).Style(s.Height(mcpRowHeight), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(noteGap)).Children(func() {
			ui.Text(server.Name).Tooltip(server.Name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
			if server.State == contract.MCPStateFailed {
				ui.Row().Tooltip(mcpFailure(server)).Style(s.Gap(noteGap), s.Align(s.Center)).Children(func() {
					a.mark(iconAlert, a.look.bad, noteIcon)
					a.figures("Connection failed", a.look.bad)
				})
				return
			}
			a.figures(mcpSubtitle(server), a.look.text2)
		})
		a.mcpConnection(server)
	})
}

func mcpSubtitle(server contract.MCPServerInfo) string {
	switch server.State {
	case contract.MCPStateOff:
		return "Off"
	case contract.MCPStateIdle:
		return "Not connected"
	}
	count, _ := mcpToolTotals(server)
	total := len(server.Tools)
	switch {
	case total == 0:
		return "No tools"
	case count != total:
		return fmt.Sprintf("%d of %s enabled", count, plural(total, "tool"))
	case total == 1:
		return "1 tool enabled"
	default:
		return "All " + plural(total, "tool") + " enabled"
	}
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
	pending := func() contract.MCPState { return a.mcp.busy.Get()[server.Name] }
	busy := func() bool { return pending() != "" }
	// Idle and failed servers are still enabled. They can be turned off
	// without having to connect first.
	if server.State == contract.MCPStateIdle || server.State == contract.MCPStateFailed {
		a.iconButton("off-"+server.Name, iconPower, "Disable "+server.Name).Disabled(busy).
			OnClick(func() { a.mcpAction(server, contract.MCPStateOff) })
	}
	key := "connect-" + server.Name
	var button ui.Element
	if server.State == contract.MCPStateConnected {
		button = a.mcpConnected(key, busy)
	} else {
		button = a.connectButton(key, func() string {
			switch pending() {
			case contract.MCPStateOff:
				return "Turning off…"
			case contract.MCPStateConnected:
				return "Connecting…"
			}
			return action
		})
	}
	label := action + " " + server.Name
	button.Label(label).Tooltip(orDefault(hint, label)).Disabled(busy).OnClick(func() { a.mcpAction(server, target) })
}

func (a *App) mcpConnected(key string, busy func() bool) ui.Element {
	hover := ui.NewSignal(false)
	return ui.ButtonBase().Key(key).OnHover(hover.Set).Style(s.Height(controlHeight), s.Padding(0, padControl),
		s.Radius(radiusControl), s.NoShrink(true), ground).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(mcpDot), s.Height(mcpDot), s.Radius(mcpDot/2), s.Background(a.look.ok), s.When(hover, s.Opacity(0)), s.When(busy, s.Opacity(0)))
			a.figuresOf(func() string {
				switch {
				case busy():
					return "Disconnecting…"
				case hover.Get():
					return "Disconnect"
				default:
					return "Connected"
				}
			}, a.look.text2).Style(s.FontSize(sizeUI), s.When(hover, s.TextColor(a.look.text)))
		})
	})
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
