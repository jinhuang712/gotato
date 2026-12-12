package window

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpView is the state of the MCP servers page.
type mcpView struct {
	// list is what the Daemon says of the servers.
	list *ui.Signal[contract.MCPServerList]
	// open is the name of the server whose tools show, or "".
	open *ui.Signal[string]
	// busy is the name of the server a call is about while it goes, and
	// problem what the last call could not do.
	busy    *ui.Signal[string]
	problem *ui.Signal[string]
}

// newMCPView returns the state of a page that knows no server.
func newMCPView() mcpView {
	return mcpView{
		list: ui.NewSignalFunc(contract.MCPServerList{}, nil), open: ui.NewSignal(""),
		busy: ui.NewSignal(""), problem: ui.NewSignal(""),
	}
}

// names are the names of the servers, in the Daemon's order. A binding that
// calls it follows the list.
func (v *mcpView) names() []string {
	servers := v.list.Get().Servers
	names := make([]string, len(servers))
	for i, server := range servers {
		names[i] = server.Name
	}
	return names
}

// serverIn is the server of a name in a list, and the zero server when it holds
// none.
func serverIn(list contract.MCPServerList, name string) contract.MCPServerInfo {
	at := slices.IndexFunc(list.Servers, func(server contract.MCPServerInfo) bool { return server.Name == name })
	if at < 0 {
		return contract.MCPServerInfo{}
	}
	return list.Servers[at]
}

// reloadMCP asks the Daemon for its MCP servers and how each stands.
func (a *App) reloadMCP() {
	if a.cfg.Backend == nil {
		return
	}
	go func() {
		list, err := a.cfg.Backend.MCPServers(a.ctx)
		a.cfg.Post(func() {
			if err == nil {
				a.mcp.list.Set(list)
			}
		})
	}()
}

// mcpChange runs a call about one MCP server on the Daemon, off the UI
// thread, and reads the servers again. When it failed, the page says what
// could not be done and undo runs.
func (a *App) mcpChange(about string, do func(ctx context.Context) error, undo func()) {
	if a.cfg.Backend == nil {
		return
	}
	v := &a.mcp
	v.problem.Set("")
	v.busy.Set(about)
	go func() {
		err := do(a.ctx)
		a.cfg.Post(func() {
			v.busy.Set("")
			if err != nil {
				v.problem.Set(problemOf("The server could not be changed", err))
				undo()
			}
			a.reloadMCP()
		})
	}()
}

// mcpPage builds the MCP servers page: what could not be done and what is
// wrong in the file, what the servers take of the context in all, then a
// card for each server, with its line and its switch, and last the way to
// ask the Agent for any other change. The page turns a server and a tool off
// and on and changes nothing else. It asks the Daemon how the servers stand
// each time it opens.
func (a *App) mcpPage() {
	v := &a.mcp
	a.reloadMCP()
	budget := func() string { return mcpBudget(v.list.Get()) }
	ui.Column().Key("mcp").Style(s.Gap(partHeadGap)).Children(func() {
		a.mcpProblems()
		ui.Show(func() bool { return budget() != "" }, func() {
			ui.Text(budget).Style(s.FontSize(sizeUI), s.TextColor(a.look.text2), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
		})
		ui.Column().Key("servers").Style(s.Gap(mcpCardGap)).Children(func() {
			ui.For(v.names, func(name string) string { return name }, a.mcpCard)
			a.plainBlock("ask", a.mcpAskRow)
		})
	})
}

// mcpBudget says what the servers take of the context in all: what every
// conversation carries for them, and what their tools add at most. It says
// nothing while no server takes anything.
func mcpBudget(list contract.MCPServerList) string {
	always, more := 0, 0
	for _, server := range list.Servers {
		if server.Tokens > 0 {
			always += server.Tokens
			more += loadable(server)
		}
	}
	if always == 0 {
		return ""
	}
	return thousands(always) + " tokens in every conversation, and up to " + thousands(more) + " more as the agent loads tools."
}

// loadable is about how many tokens the tools of a server that are on add to
// the context once the Agent has loaded each.
func loadable(server contract.MCPServerInfo) int {
	sum := 0
	for _, t := range server.Tools {
		if !t.Disabled {
			sum += t.Tokens
		}
	}
	return sum
}

// mcpAsk is what the row that asks the Agent says.
const mcpAsk = "Add or change a server? Ask the agent"

// mcpAskRow builds the row that asks the Agent to add, change or remove a
// server, in a new conversation.
func (a *App) mcpAskRow() {
	ui.ButtonBase().Key("mcp-ask").Label(mcpAsk).OnClick(a.askForMCP).
		Style(s.TextColor(a.look.text2), s.Hover(s.TextColor(a.look.text))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(askRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				ui.Icon(iconCompose).Style(s.Width(mcpSlot), s.Height(mcpSlot), s.NoShrink(true))
				ui.Text(mcpAsk).Style(s.FontSize(sizeUI), s.SingleLine(true))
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
	return "Help me set up an MCP server. They are listed in " + file + ` under "mcpServers": `
}

// mcpFileButton builds Open mcp.json at the end of the page's title, once
// the file names a server or holds a problem, so that it is there to open.
func (a *App) mcpFileButton() {
	shown := func() bool {
		list := a.mcp.list.Get()
		return a.cfg.OpenPath != nil && list.Path != "" && len(list.Servers)+len(list.Problems) > 0
	}
	ui.Show(shown, func() {
		a.textButton("mcp-file", "Open "+contract.MCPFile, nil, nil).Style(s.NoShrink(true), s.TextColor(a.look.text2)).
			OnClick(func() { a.cfg.OpenPath(a.mcp.list.Peek().Path) })
	})
}

// mcpProblems builds what the last call could not do, and what is wrong in
// the file, in red.
func (a *App) mcpProblems() {
	v := &a.mcp
	bad := s.Of(s.FontSize(sizeCaption), s.TextColor(a.look.bad), s.MaxLines(2), s.Padding(0, rowEnd, gapLoose, rowStart))
	ui.Show(func() bool { return v.problem.Get() != "" }, func() {
		ui.Text(v.problem.Get).Style(bad)
	})
	ui.For(func() []string { return v.list.Get().Problems }, func(problem string) string { return problem }, func(problem string) {
		ui.Text(problem).Style(bad)
	})
}

// The sizes of the page, in points: the room between two cards, the height
// of a server's line and of a tool's, the room of the dot of a state and the
// dot, the column of a name and the column of a count, and the chevron of a
// line that unfolds.
const (
	mcpCardGap    = 10
	mcpRowHeight  = 42
	mcpToolHeight = 28
	mcpSlot       = 16
	mcpDot        = 8
	mcpNameWidth  = 160
	mcpCountWidth = 92
	mcpChevron    = 12
)

// mcpCard builds one server as a card of its own: its line, which a click
// unfolds to its tools, and its switch.
func (a *App) mcpCard(name string) {
	v := &a.mcp
	info := func() contract.MCPServerInfo { return serverIn(v.list.Get(), name) }
	open := func() bool { return v.open.Get() == name }
	a.plainBlock("mcp-"+name, func() {
		ui.Row().Style(s.Height(mcpRowHeight), s.Padding(0, rowEnd, 0, rowStart), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
			ui.ButtonBase().Key("mcp-open-"+name).Label(name).Style(s.Grow(1), s.MinWidth(0)).
				OnClick(func() { v.open.Set(toggledName(v.open.Peek(), name)) }).
				Children(func() { a.mcpLine(name, info, open) })
			a.mcpSwitch(name)
		})
		ui.Show(open, func() { a.mcpDetail(info) })
	})
}

// mcpLine builds the line of a server: a dot in the color of how it stands,
// its name, how it stands in words, in red when it failed, what it takes of
// the context, and the chevron of a line that unfolds.
func (a *App) mcpLine(name string, info func() contract.MCPServerInfo, open func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(mcpSlot), s.Height(mcpSlot), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Box().Style(s.Width(mcpDot), s.Height(mcpDot), s.Radius(mcpDot/2), s.Background(func() s.Color { return a.mcpInk(info().State) }))
		})
		ui.Text(name).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Width(mcpNameWidth), s.NoShrink(true),
			s.TextColor(a.look.text), s.When(func() bool { return info().Disabled }, s.TextColor(a.look.muted)))
		ui.Text(func() string { return mcpNoteOf(info(), a.mcp.busy.Get()) }).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.Grow(1), s.MinWidth(0),
			s.TextColor(a.look.muted), s.When(func() bool { return info().State == contract.MCPStateFailed }, s.TextColor(a.look.bad)))
		a.mcpCount(func() string { return mcpTakes(info()) })
		ui.Show(open, func() { a.mcpChevronOf(iconDown) }, func() { a.mcpChevronOf(iconRight) })
	})
}

// mcpCount builds a count of tokens in the column of counts, its digits
// under one another.
func (a *App) mcpCount(count func() string) {
	ui.Text(count).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true),
		s.Width(mcpCountWidth), s.NoShrink(true), s.TextAlign(s.End), s.FontFeatures("tnum"))
}

// mcpChevronOf builds the chevron of a line that unfolds.
func (a *App) mcpChevronOf(svg *ui.SVG) {
	ui.Icon(svg).Style(s.Width(mcpChevron), s.Height(mcpChevron), s.NoShrink(true), s.TextColor(a.look.muted))
}

// mcpInk is the color of the dot of a state of a server: red when it failed,
// and none otherwise, since a server that answers says nothing and the switch
// says one that is off.
func (a *App) mcpInk(state contract.MCPState) s.Color {
	if state == contract.MCPStateFailed {
		return a.look.bad
	}
	return s.Transparent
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

// toggledName is the name that is open after a click on name.
func toggledName(open, name string) string {
	if open == name {
		return ""
	}
	return name
}

// mcpNoteOf is how a server stands, in words: that a call about it goes, why
// it failed, nothing while it is off, which its switch says, that it was never
// started, else how many of its tools are on.
func mcpNoteOf(server contract.MCPServerInfo, busy string) string {
	switch {
	case busy == server.Name:
		return "Checking"
	case server.State == contract.MCPStateFailed:
		return mcpFailure(server)
	case server.State == contract.MCPStateOff:
		return ""
	case server.State == contract.MCPStateIdle && len(server.Tools) == 0:
		return "Not started"
	}
	return toolCount(server.Tools)
}

// toolCount is how many tools of a server are on, of how many when some are
// off.
func toolCount(tools []contract.MCPTool) string {
	on := 0
	for _, t := range tools {
		if !t.Disabled {
			on++
		}
	}
	switch {
	case len(tools) == 0:
		return "No tools"
	case on < len(tools):
		return strconv.Itoa(on) + " of " + strconv.Itoa(len(tools)) + " tools"
	case on == 1:
		return "1 tool"
	}
	return strconv.Itoa(on) + " tools"
}

// mcpTakes is the two counts of a server, as the page's first line gives
// them of all: about how many tokens of every conversation it takes, and how
// many its tools that are on add at most. A server that takes nothing has
// none.
func mcpTakes(server contract.MCPServerInfo) string {
	if server.Tokens == 0 {
		return ""
	}
	return thousands(server.Tokens) + " + " + thousands(loadable(server))
}

// mcpSwitch builds the switch that turns a server off and on. It follows
// what the Daemon says and goes back when the Daemon refused the change.
// Turned on, the server is connected at once, so that its line says whether
// it works.
func (a *App) mcpSwitch(name string) {
	listed := func() bool { return !serverIn(a.mcp.list.Get(), name).Disabled }
	on := ui.NewSignal(ui.Untrack(listed))
	a.onOff("mcp-on-"+name, on, name+" on")
	ui.Watch(listed, func(now, _ bool) { on.Set(now) })
	ui.Watch(on.Get, func(now, _ bool) {
		if now == ui.Untrack(listed) {
			return
		}
		a.mcpChange(name, func(ctx context.Context) error { return a.turnMCP(ctx, name, now) }, func() { on.Set(!now) })
	})
}

// turnMCP turns a server off or on on the Daemon, and connects one turned on.
func (a *App) turnMCP(ctx context.Context, name string, on bool) error {
	off := !on
	if _, err := a.cfg.Backend.ChangeMCPServer(ctx, name, contract.ChangeMCPServer{Disabled: &off}); err != nil || off {
		return err
	}
	_, err := a.cfg.Backend.CheckMCPServer(ctx, name)
	return err
}

// mcpDetail builds what unfolds under a server, in line with its name: its
// tools, a row each, then what it runs and the names its entry sets.
func (a *App) mcpDetail(info func() contract.MCPServerInfo) {
	quiet := s.Of(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.MinWidth(0), s.MaxLines(2), s.Padding(0, rowEnd, 0, rowStart+mcpSlot+rowGap))
	ui.Column().Key("detail").Style(s.Padding(0, 0, gapTight, 0)).Children(func() {
		ui.For(func() []string { return toolsBySize(info()) }, func(tool string) string { return tool }, func(tool string) {
			a.mcpToolRow(info, tool)
		})
		ui.Text(func() string { return mcpTarget(info()) }).Selectable().Style(quiet, s.Font("monospace"), s.Margin(gapTight, 0, 0, 0))
		ui.Show(func() bool { return mcpSets(info()) != "" }, func() {
			ui.Text(func() string { return mcpSets(info()) }).Style(quiet, s.Margin(gapTight, 0, 0, 0))
		})
	})
}

// toolsBySize are the names of a server's tools, the one that adds the most
// to the context first, since that is the one to turn off first.
func toolsBySize(server contract.MCPServerInfo) []string {
	tools := slices.Clone(server.Tools)
	slices.SortStableFunc(tools, func(x, y contract.MCPTool) int { return y.Tokens - x.Tokens })
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	return names
}

// toolIn is the tool of a name among a server's, and the zero tool when it
// has none.
func toolIn(server contract.MCPServerInfo, name string) contract.MCPTool {
	at := slices.IndexFunc(server.Tools, func(t contract.MCPTool) bool { return t.Name == name })
	if at < 0 {
		return contract.MCPTool{}
	}
	return server.Tools[at]
}

// mcpToolRow builds one tool of a server, in the columns of the server's
// line: its name, a line of what it does, about how many tokens it adds to
// the context once the Agent has loaded it, and under the server's switch
// the check that a click on the row turns off and on.
func (a *App) mcpToolRow(info func() contract.MCPServerInfo, name string) {
	tool := func() contract.MCPTool { return toolIn(info(), name) }
	on := func() bool { return !tool().Disabled }
	off := func() bool { return tool().Disabled }
	server := ui.Untrack(info).Name
	ui.ButtonBase().Key("tool-" + name).Label(name + " on").OnClick(func() { a.turnTool(server, name, ui.Untrack(off)) }).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(mcpToolHeight), s.Padding(0, rowEnd, 0, rowStart+mcpSlot+rowGap), s.Gap(rowGap), s.Align(s.Center)).Children(func() {
				ui.Text(name).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.Width(mcpNameWidth), s.NoShrink(true),
					s.TextColor(a.look.text), s.When(off, s.TextColor(a.look.muted))).TruncateMiddle()
				ui.Text(func() string { return tool().Description }).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				a.mcpCount(func() string { return "+" + thousands(tool().Tokens) })
				ui.Box().Style(s.Width(mcpChevron), s.NoShrink(true))
				ui.Box().Style(s.Width(switchWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() { a.mcpCheck(on) })
			})
		})
}

// turnTool turns one tool of a server off or on on the Daemon. The check
// follows what the Daemon says then.
func (a *App) turnTool(server, tool string, on bool) {
	a.mcpChange("", func(ctx context.Context) error {
		_, err := a.cfg.Backend.ChangeMCPServer(ctx, server, contract.ChangeMCPServer{Tools: map[string]bool{tool: on}})
		return err
	}, func() {})
}

// The sizes of a tool's check, in points: its side, how round its corners
// are, and the mark in it.
const (
	mcpBox      = 14
	mcpBoxRound = 4
	mcpBoxMark  = 11
)

// mcpCheck builds the check of a tool: filled with a mark while the tool is
// on, an outline while it is off.
func (a *App) mcpCheck(on func() bool) {
	ui.Box().Style(s.Width(mcpBox), s.Height(mcpBox), s.NoShrink(true), s.Radius(mcpBoxRound), s.Align(s.Center), s.Justify(s.Center),
		s.Dynamic(func() s.Attr {
			if on() {
				return s.Background(a.look.solid)
			}
			return s.Shadow(s.BoxShadow{Spread: 1, Color: a.look.line2})
		})).Children(func() {
		ui.Show(on, func() {
			ui.Icon(iconCheck).Style(s.Width(mcpBoxMark), s.Height(mcpBoxMark), s.TextColor(a.look.onSolid))
		})
	})
}

// mcpTarget is what a server runs, or where it is.
func mcpTarget(server contract.MCPServerInfo) string {
	if server.Kind == contract.MCPKindHTTP {
		return server.URL
	}
	return strings.Join(append([]string{server.Command}, server.Args...), " ")
}

// mcpSets names what an entry sets for its server, never a value: its
// environment, or its headers.
func mcpSets(server contract.MCPServerInfo) string {
	names := append(slices.Clone(server.EnvNames), server.HeaderNames...)
	if len(names) == 0 {
		return ""
	}
	return "Sets " + strings.Join(names, ", ")
}
