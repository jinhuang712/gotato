package window

import (
	"cmp"
	"fmt"
	"slices"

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

// mcpKeyWords are the words of a server that failed and waits for a key, which say
// what the person can do about it.
var mcpKeyWords = map[contract.MCPKey]string{
	contract.MCPKeyMissing: "No key yet",
	contract.MCPKeyRefused: "Key refused",
}

// standingOf is how a server stands.
func standingOf(server contract.MCPServerInfo) mcpStanding {
	words := mcpWords[server.State]
	st := mcpStanding{state: server.State, word: words[0], short: words[1], tools: len(server.Tools)}
	if server.State == contract.MCPStateFailed {
		st.why = capitalized(cmp.Or(server.Error, "Could not connect"))
		if words := mcpKeyWords[server.Key]; words != "" {
			st.word, st.short = words, words
		}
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

// listed says that the server told its tools, now or before it went idle.
func (st mcpStanding) listed() bool {
	return st.state == contract.MCPStateConnected || st.tools > 0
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
	// ready is how many of the servers work.
	ready outOf
	// tools is how many of their tools are on, and -1 while no server that works
	// has listed any.
	tools, failed int
	// failure is the first server that failed, and fault the short word for how.
	failure, fault string
}

// readyWords says how many of the servers are ready.
func (m mcpSummary) readyWords() string { return m.ready.tight() + " ready" }

func mcpSummaryOf(list contract.MCPServerList) mcpSummary {
	result := mcpSummary{ready: outOf{all: len(list.Servers)}}
	listed := false
	for _, server := range list.Servers {
		switch st := standingOf(server); {
		case st.works():
			result.ready.n++
			result.tools += st.enabled
			listed = listed || st.listed()
		case st.state == contract.MCPStateFailed:
			result.failed++
			if result.failed == 1 {
				result.failure, result.fault = server.Name, st.short
			}
		}
	}
	if result.ready.n > 0 && !listed {
		result.tools = -1
	}
	return result
}
