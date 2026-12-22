package window

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// mcpUse is what one server, or one of its tools, takes in a conversation: its
// tokens in the last request, and its calls since the conversation began.
type mcpUse struct {
	server, tool string
	// color is the place of the server's color, the same for all its tools.
	color int
	// tokens are the definitions the model was told and the calls and results
	// still in its context.
	tokens int
	// calls counts the calls, and took is the time of those that ended.
	calls, ended int
	took         time.Duration
}

func (u *mcpUse) add(v mcpUse) {
	u.tokens += v.tokens
	u.calls += v.calls
	u.ended += v.ended
	u.took += v.took
}

// mcpUses is what the servers of a conversation take, by server and by tool.
type mcpUses struct {
	total   int
	servers map[string]mcpUse
	tools   map[string]mcpUse
}

// mcpUsesOf reads what each server takes: the definitions from the Daemon's
// list, the calls and their results from the parts of the last request, and
// the counts from the conversation. A server that left Settings still counts
// while the context holds something of it.
func mcpUsesOf(list []contract.SessionMCPServer, parts []core.ContextPart, items []*timeline.Item) mcpUses {
	uses := mcpUses{servers: map[string]mcpUse{}, tools: map[string]mcpUse{}}
	for _, server := range list {
		uses.told(server)
	}
	for _, part := range parts {
		if part.Kind == core.ContextPartKindToolCall || part.Kind == core.ContextPartKindToolResult {
			uses.addTool(part.Name, mcpUse{tokens: part.Tokens})
		}
	}
	for _, item := range items {
		if item.Tool != nil {
			uses.addTool(item.Tool.ToolID, callUse(item.Tool))
		}
	}
	uses.color()
	return uses
}

// told adds the definitions of a server that the model was told. The line that
// stands for many tools is the server's alone.
func (u *mcpUses) told(server contract.SessionMCPServer) {
	u.addServer(server.Name, mcpUse{tokens: server.Told[""]})
	for tool, tokens := range server.Told {
		if tool != "" {
			u.addTool(server.Name+"."+tool, mcpUse{tokens: tokens})
		}
	}
}

// addTool adds to a tool and to its server, when id names a server's tool.
func (u *mcpUses) addTool(id string, v mcpUse) {
	server, tool, ok := contract.MCPToolOf(id)
	if !ok {
		return
	}
	u.addServer(server, v)
	of := u.tools[id]
	of.server, of.tool = server, tool
	of.add(v)
	u.tools[id] = of
}

func (u *mcpUses) addServer(name string, v mcpUse) {
	u.total += v.tokens
	of := u.servers[name]
	of.server = name
	of.add(v)
	u.servers[name] = of
}

// callUse counts one call, with its time once it ended.
func callUse(call *timeline.ToolCall) mcpUse {
	use := mcpUse{calls: 1}
	if call.State == timeline.ToolOK || call.State == timeline.ToolFailed {
		use.ended, use.took = 1, call.Elapsed
	}
	return use
}

// color gives each server its color by its name, so none changes with a sort
// or a new call.
func (u mcpUses) color() {
	names := make([]string, 0, len(u.servers))
	for name := range u.servers {
		names = append(names, name)
	}
	slices.Sort(names)
	for name, use := range u.servers {
		use.color = slices.Index(names, name)
		u.servers[name] = use
	}
	for id, use := range u.tools {
		use.color = u.servers[use.server].color
		u.tools[id] = use
	}
}

// share is what use takes of all servers together.
func (u mcpUses) share(use mcpUse) string {
	if u.total == 0 {
		return "0%"
	}
	return shareText(float64(use.tokens) / float64(u.total))
}

func tokensText(n int) string {
	if n == 1 {
		return "1 token"
	}
	return contextNumber(n) + " tokens"
}

// shownTenth is the smallest time an average is written in.
const shownTenth = 100 * time.Millisecond

// averageText is the average time of the calls that ended.
func (u mcpUse) averageText() string {
	if u.ended == 0 {
		return ""
	}
	mean := u.took / time.Duration(u.ended)
	switch {
	case mean < shownTenth/2:
		return "<0.1 s avg"
	case mean < time.Minute:
		return fmt.Sprintf("%.1f s avg", mean.Seconds())
	}
	return seconds(mean) + " avg"
}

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
	name, under, why string
	tone             mcpTone
	color            int
	// Each column shows two lines, or one in a quiet ink.
	context, calls, process [2]string
	// on is the switch, and fixed says this page cannot turn it.
	on, fixed bool
}

// serverLine is a server's row.
func serverLine(server contract.SessionMCPServer, uses mcpUses) mcpLine {
	use := uses.servers[server.Name]
	line := mcpLine{name: server.Name, color: use.color, on: !server.Off && !server.Disabled, fixed: server.Disabled}
	enabled, _ := mcpToolTotals(server.MCPServerInfo)
	tools := plural(len(server.Tools), "tool")
	switch {
	case server.Disabled:
		line.tone, line.under = mcpToneOff, "Off in Settings"
	case server.Off:
		line.tone, line.under = mcpToneOff, "Off"
	case server.State == contract.MCPStateFailed:
		line.tone, line.under, line.why = mcpToneFailed, "Connection failed", mcpFailure(server.MCPServerInfo)
		tools = ""
	default:
		line.under = "Idle"
		if server.State == contract.MCPStateConnected {
			line.under = "Connected"
		}
		tools = fmt.Sprintf("%d of %s", enabled, tools)
	}
	if tools != "" && len(server.Tools) > 0 {
		line.under += " · " + tools
	}
	if line.tone == mcpToneOn || use.tokens > 0 || use.calls > 0 {
		line.fill(use, uses)
	}
	if line.tone == mcpToneOn {
		line.process = processText(server)
	}
	return line
}

func (l *mcpLine) fill(use mcpUse, uses mcpUses) {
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
		line := mcpLine{name: name, under: "Not in Settings", tone: mcpToneOff, color: uses.servers[name].color, fixed: true}
		line.fill(uses.servers[name], uses)
		lines = append(lines, line)
	}
	return lines
}

func sortedNames(servers map[string]mcpUse) []string {
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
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
		lines[i] = mcpLine{name: r.use.tool, under: said[r.id], why: r.id, color: r.use.color}
		lines[i].fill(r.use, uses)
	}
	return lines
}
