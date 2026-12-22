package window

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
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
	// changed counts the notices of a change of the servers.
	changed *ui.Signal[uint64]
}

func newMCPView() mcpView {
	return mcpView{
		list:      ui.NewSignalFunc(contract.MCPServerList{}, nil),
		usage:     ui.NewSignal(false),
		by:        ui.NewSignal(0),
		busy:      ui.NewSignalFunc(map[string]contract.MCPState{}, nil),
		problem:   ui.NewSignal(""),
		loadError: ui.NewSignal(""),
		changed:   ui.NewSignal(uint64(0)),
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
			if info.Name != "" && info.Disabled != server.Disabled {
				a.settingsChanged(everyConversation)
			}
			v.keep(info)
			a.reloadMCP()
		})
	}()
}

// keep puts info in the place of the server of its name in the list. The
// reply of a change can be the last good listing when the next read fails.
func (v *mcpView) keep(info contract.MCPServerInfo) {
	servers := v.list.Peek().Servers
	if i := slices.IndexFunc(servers, func(s contract.MCPServerInfo) bool { return s.Name == info.Name }); i >= 0 {
		servers[i] = info
		v.list.Notify()
	}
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
	mcpAsk        = "Set up with the agent"
	mcpRowHeight  = 58
	mcpDot        = 6
	mcpPowerWidth = 72
)

var iconMCPUsage = icon(`<path d="M2.5 2.5v11h11M5.5 7.5v3M9 3.5v7M12.5 6v4.5"/>`)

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

// mcpConnection keeps power in the same place in every state. Connected
// is just a status. Starting or retrying an enabled server leaves the file alone.
func (a *App) mcpConnection(server contract.MCPServerInfo) {
	pending := func() contract.MCPState { return a.mcp.busy.Get()[server.Name] }
	busy := func() bool { return pending() != "" }
	switch server.State {
	case contract.MCPStateConnected:
		ui.Row().Style(s.NoShrink(true), s.Gap(gapTight), s.Align(s.Center), s.Margin(0, gapTight, 0, 0)).Children(func() {
			ui.Box().Style(s.Width(mcpDot), s.Height(mcpDot), s.Radius(mcpDot/2), s.Background(a.look.ok))
			a.figures("Connected", a.look.text2)
		})
	case contract.MCPStateFailed, contract.MCPStateIdle:
		a.mcpCheckButton(server, busy)
	}

	action, target := "Turn off", contract.MCPStateOff
	if server.Disabled {
		action, target = "Turn on", contract.MCPStateConnected
	}
	a.connectButton("power-"+server.Name, func() string {
		if pending() == contract.MCPStateOff {
			return "Turning off…"
		}
		if server.Disabled && busy() {
			return "Turning on…"
		}
		return action
	}).Label(action+" "+server.Name).Disabled(busy).
		Style(s.MinWidth(mcpPowerWidth), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.look.text)).
		OnClick(func() { a.mcpAction(server, target) })
}

func (a *App) mcpCheckButton(server contract.MCPServerInfo, busy func() bool) {
	action, hint := "Connect", "Not connected"
	if server.State == contract.MCPStateFailed {
		action, hint = "Retry", mcpFailure(server)
	}
	a.textButtonOf("check-"+server.Name, func() string {
		if a.mcp.busy.Get()[server.Name] == contract.MCPStateConnected {
			return "Connecting…"
		}
		return action
	}, nil, nil).Label(action + " " + server.Name).Tooltip(hint).Disabled(busy).
		OnClick(func() { a.mcpAction(server, contract.MCPStateConnected) })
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

func (a *App) mcpProblems() {
	v := &a.mcp
	a.pageProblems([]*ui.Signal[string]{v.loadError, v.problem}, func() []string { return v.list.Get().Problems })
}

// pageProblems builds what the last calls of a page could not do, and what is
// wrong in its files, in red.
func (a *App) pageProblems(failed []*ui.Signal[string], inFiles func() []string) {
	bad := s.Of(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	for _, problem := range failed {
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(bad) })
	}
	ui.For(inFiles, func(problem string) string { return problem }, func(problem string) {
		ui.Text(sentence(problem)).Style(bad)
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
