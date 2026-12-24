package window

import (
	"cmp"
	"maps"
	"slices"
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

// plus is u with what v takes added.
func (u mcpUse) plus(v mcpUse) mcpUse {
	u.tokens += v.tokens
	u.calls += v.calls
	u.ended += v.ended
	u.took += v.took
	return u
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
// while the context holds something of it. All tokens are at the rate of the
// Context, whose window they are shares of.
func mcpUsesOf(list []contract.SessionMCPServer, held *timeline.Contents, items []*timeline.Item) mcpUses {
	uses := mcpUses{servers: map[string]mcpUse{}, tools: map[string]mcpUse{}}
	for _, server := range list {
		uses.told(server, held.Rate)
	}
	for _, part := range held.Parts {
		if part.Kind == core.ContextPartKindToolCall || part.Kind == core.ContextPartKindToolResult {
			uses.addTool(part.Name, mcpUse{tokens: part.Tokens})
		}
	}
	for _, item := range items {
		if item.Tool != nil {
			uses.addTool(item.Tool.ToolID, callUse(item.Tool))
		}
	}
	uses.giveColors()
	return uses
}

// told adds the definitions of a server that the model was told. The line that
// stands for many tools is the server's alone. The Daemon estimates them, and
// rate gives them in the provider's tokens.
func (u *mcpUses) told(server contract.SessionMCPServer, rate timeline.TokenRate) {
	u.addServer(server.Name, mcpUse{tokens: rate.Tokens(server.Told[""])})
	for tool, tokens := range server.Told {
		if tool != "" {
			u.addTool(contract.MCPToolID(server.Name, tool), mcpUse{tokens: rate.Tokens(tokens)})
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
	of := u.tools[id].plus(v)
	of.server, of.tool = server, tool
	u.tools[id] = of
}

func (u *mcpUses) addServer(name string, v mcpUse) {
	u.total += v.tokens
	of := u.servers[name].plus(v)
	of.server = name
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

// giveColors gives each server its color by its name, so none changes with a
// sort or a new call.
func (u *mcpUses) giveColors() {
	for i, name := range sortedNames(u.servers) {
		use := u.servers[name]
		use.color = i
		u.servers[name] = use
	}
	for id, use := range u.tools {
		use.color = u.servers[use.server].color
		u.tools[id] = use
	}
}

// share is what use takes of all servers together.
func (u *mcpUses) share(use mcpUse) string {
	if u.total == 0 {
		return "0%"
	}
	return shareText(float64(use.tokens) / float64(u.total))
}

// averageText is the average time of the calls that ended.
func (u mcpUse) averageText() string {
	if u.ended == 0 {
		return ""
	}
	return cmp.Or(latency(u.took/time.Duration(u.ended)), "<1 ms") + " avg"
}

func sortedNames(servers map[string]mcpUse) []string { return slices.Sorted(maps.Keys(servers)) }
