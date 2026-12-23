package window

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpStanding is how an MCP server stands, as the card, the page of a
// conversation and Settings say it. Each writes as much of it as it has room for.
type mcpStanding struct {
	state contract.MCPState
	// word says the state, and short says it where the server's name leads the
	// line.
	word, short string
	// why is what made a failed server fail.
	why string
	// tools is how many tools the server listed, enabled how many of them are on,
	// and tokens what the definitions of these take of a context.
	tools, enabled, tokens int
}

// mcpWords are the words of each state of a server, the long and the short.
var mcpWords = map[contract.MCPState][2]string{
	contract.MCPStateConnected: {"Connected", "Connected"},
	contract.MCPStateIdle:      {"Idle", "Idle"},
	contract.MCPStateFailed:    {"Connection failed", "Failed"},
	contract.MCPStateOff:       {"Off", "Off"},
}

// standingOf is how a server stands.
func standingOf(server contract.MCPServerInfo) mcpStanding {
	words := mcpWords[server.State]
	st := mcpStanding{state: server.State, word: words[0], short: words[1], tools: len(server.Tools)}
	if server.State == contract.MCPStateFailed {
		// The Daemon puts the server's name before the reason, which stands beside it.
		st.why = capitalized(cmp.Or(strings.TrimPrefix(server.Error, "mcp "+server.Name+": "), "Could not connect"))
	}
	for _, tool := range server.Tools {
		if !tool.Disabled {
			st.enabled++
			st.tokens += tool.Tokens
		}
	}
	return st
}

// standingIn is how a server stands in a conversation, where one that the person
// turned off for it alone is off too.
func standingIn(server contract.SessionMCPServer) mcpStanding {
	if server.Off || server.Disabled {
		server.State = contract.MCPStateOff
	}
	return standingOf(server.MCPServerInfo)
}

// works says that a conversation can call the server's tools: an idle server
// starts with the next Run.
func (st mcpStanding) works() bool {
	return st.state == contract.MCPStateConnected || st.state == contract.MCPStateIdle
}

// toolWords says how many of the tools are enabled.
func (st mcpStanding) toolWords() string {
	switch {
	case st.tools == 0:
		return "No tools"
	case st.enabled != st.tools:
		return fmt.Sprintf("%s of %s enabled", grouped(st.enabled), plural(st.tools, "tool"))
	case st.tools == 1:
		return "1 tool enabled"
	}
	return "All " + plural(st.tools, "tool") + " enabled"
}

// withOff is list with the servers named in off turned off.
func withOff(list contract.MCPServerList, off []string) contract.MCPServerList {
	if len(off) == 0 {
		return list
	}
	list.Servers = slices.Clone(list.Servers)
	for i := range list.Servers {
		if slices.Contains(off, list.Servers[i].Name) {
			list.Servers[i].State = contract.MCPStateOff
		}
	}
	return list
}

// mcpSummary counts the servers and the tools a conversation has.
type mcpSummary struct {
	connected, total, tools, failed int
	// failure is the first server that failed.
	failure string
}

func mcpSummaryOf(list contract.MCPServerList) mcpSummary {
	result := mcpSummary{total: len(list.Servers)}
	for _, server := range list.Servers {
		switch st := standingOf(server); st.state {
		case contract.MCPStateConnected:
			result.connected++
			result.tools += st.enabled
		case contract.MCPStateFailed:
			result.failed++
			result.failure = cmp.Or(result.failure, server.Name)
		}
	}
	return result
}

func (m mcpSummary) ratio() string { return fmt.Sprintf("%d/%d", m.connected, m.total) }
