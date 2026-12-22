package window

import (
	"fmt"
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

func sortedNames(servers map[string]mcpUse) []string {
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
