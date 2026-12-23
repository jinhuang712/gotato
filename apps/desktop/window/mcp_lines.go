package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The units of memory, in bytes.
const (
	megabyte = 1 << 20
	gigabyte = 1 << 30
)

func memoryText(bytes int64) string {
	if bytes >= gigabyte {
		return strconv.FormatFloat(float64(bytes)/gigabyte, 'f', 1, 64) + " GB"
	}
	return strconv.FormatInt(max(1, (bytes+megabyte/2)/megabyte), 10) + " MB"
}

// mcpTone is how a row of the page reads.
type mcpTone int

const (
	mcpToneOn mcpTone = iota
	mcpToneFailed
	mcpToneOff
)

// mcpLine is one row of the page as it shows. It is comparable, so that a row
// is built again only when something in it changed.
type mcpLine struct {
	// key names the row in its list, and tip is what the pointer is told.
	key, name, under, tip string

	tone  mcpTone
	color int
	// counted says the columns of the context and the calls are filled. Each
	// column shows two lines, or one in a quiet ink.
	counted                 bool
	context, calls, process [2]string
	// on is the switch, and fixed says this page cannot turn it.
	on, fixed bool
}

// serverLine is a server's row.
func serverLine(server contract.SessionMCPServer, uses mcpUses) mcpLine {
	use := uses.servers[server.Name]
	line := mcpLine{key: server.Name, name: server.Name, color: use.color, on: !server.Off && !server.Disabled, fixed: server.Disabled}
	line.standing(server)
	if line.tone == mcpToneOn || use.tokens > 0 || use.calls > 0 {
		line.fill(use, uses)
	}
	if line.tone == mcpToneOn {
		line.process = processText(server)
	}
	return line
}

// standing says whether the server works, and what of its tools is known then.
func (l *mcpLine) standing(server contract.SessionMCPServer) {
	tools := plural(len(server.Tools), "tool")
	switch {
	case server.State == contract.MCPStateFailed && l.on:
		l.tone, l.under, l.tip = mcpToneFailed, "Connection failed", mcpFailure(server.MCPServerInfo)
		return
	case server.Disabled:
		l.tone, l.under = mcpToneOff, "Off in Settings"
	case server.Off:
		l.tone, l.under = mcpToneOff, "Off"
	default:
		l.under = "Idle"
		if server.State == contract.MCPStateConnected {
			l.under = "Connected"
		}
		enabled, _ := mcpToolTotals(server.MCPServerInfo)
		tools = fmt.Sprintf("%d of %s", enabled, tools)
	}
	if len(server.Tools) > 0 {
		l.under += " · " + tools
	}
}

func (l *mcpLine) fill(use mcpUse, uses mcpUses) {
	l.counted = true
	l.context = [2]string{uses.share(use), tokensText(use.tokens)}
	l.calls = [2]string{"Not called"}
	if use.calls > 0 {
		l.calls = [2]string{plural(use.calls, "call"), use.averageText()}
	}
}

func processText(server contract.SessionMCPServer) [2]string {
	switch {
	case server.Kind == contract.MCPKindHTTP:
		return [2]string{"Remote"}
	case server.Process == nil:
		return [2]string{"Not running"}
	}
	return [2]string{memoryText(server.Process.MemoryBytes), fmt.Sprintf("%.0f%% CPU", server.Process.CPUPercent)}
}

// serverLines are the rows of the servers in the order of the Daemon's list,
// and after them each that left Settings and still has a part of the context.
func serverLines(list []contract.SessionMCPServer, uses mcpUses) []mcpLine {
	lines := make([]mcpLine, 0, len(uses.servers))
	known := map[string]bool{}
	for _, server := range list {
		known[server.Name] = true
		lines = append(lines, serverLine(server, uses))
	}
	for _, name := range sortedNames(uses.servers) {
		if known[name] {
			continue
		}
		line := mcpLine{key: name, name: name, under: "Not in Settings", tone: mcpToneOff, color: uses.servers[name].color, fixed: true}
		line.fill(uses.servers[name], uses)
		lines = append(lines, line)
	}
	return lines
}

// toolLines are the rows of the tools the conversation can call or has called,
// the one with the most of the context first.
func toolLines(list []contract.SessionMCPServer, uses mcpUses) []mcpLine {
	type row struct {
		id  string
		use mcpUse
	}
	said := map[string]string{}
	var rows []row
	for _, server := range list {
		on := !server.Off && !server.Disabled && server.State != contract.MCPStateFailed
		for _, tool := range server.Tools {
			id := server.Name + "." + tool.Name
			said[id] = tool.Description
			if _, used := uses.tools[id]; !used && on && !tool.Disabled {
				rows = append(rows, row{id, mcpUse{server: server.Name, tool: tool.Name, color: uses.servers[server.Name].color}})
			}
		}
	}
	for id, use := range uses.tools {
		rows = append(rows, row{id, use})
	}
	slices.SortFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(b.use.tokens, a.use.tokens), cmp.Compare(b.use.calls, a.use.calls), strings.Compare(a.id, b.id))
	})
	lines := make([]mcpLine, len(rows))
	for i, r := range rows {
		lines[i] = mcpLine{key: r.id, name: r.use.tool, under: said[r.id], tip: r.id, color: r.use.color}
		lines[i].fill(r.use, uses)
	}
	return lines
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
	switch l.tone {
	case mcpToneFailed:
		under, dot = v.look.bad, v.look.bad
	case mcpToneOff:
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
