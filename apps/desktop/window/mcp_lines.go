package window

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpLine is one row of the page as it shows. It is comparable, so that a row
// is built again only when something in it changed.
type mcpLine struct {
	// key names the row in its list, and tip is what the pointer is told.
	key, name, under, tip string

	// state is how a server stands, and "" for a tool.
	state contract.MCPState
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
	use, st := uses.servers[server.Name], standingIn(server)
	line := mcpLine{
		key: server.Name, name: server.Name, under: st.word, tip: st.why, state: st.state, color: use.color,
		on: !server.Off && !server.Disabled, fixed: server.Disabled,
	}
	if server.Disabled {
		line.under = "Off in Settings"
	}
	if st.tools > 0 && st.state != contract.MCPStateFailed {
		line.under += " · " + toolsHere(st)
	}
	if st.works() || use.tokens > 0 || use.calls > 0 {
		line.fill(use, uses)
	}
	if st.works() {
		line.process = processText(server)
	}
	return line
}

// toolsHere counts the tools of a server: those enabled among them while it works.
func toolsHere(st mcpStanding) string {
	if !st.works() {
		return plural(st.tools, "tool")
	}
	return fmt.Sprintf("%s of %s", grouped(st.enabled), plural(st.tools, "tool"))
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
	return [2]string{memoryText(server.Process.MemoryBytes), shareText(server.Process.CPUPercent/percent) + " CPU"}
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
		line := mcpLine{key: name, name: name, under: "Not in Settings", state: contract.MCPStateOff, color: uses.servers[name].color, fixed: true}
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
		works := standingIn(server).works()
		for _, tool := range server.Tools {
			id := contract.MCPToolID(server.Name, tool.Name)
			said[id] = tool.Description
			if _, used := uses.tools[id]; !used && works && !tool.Disabled {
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
