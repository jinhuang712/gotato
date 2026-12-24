package window

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// sessionServers are four servers as a conversation has them: one with a
// process, one over HTTP, one that failed and one turned off for it alone.
func sessionServers() []contract.SessionMCPServer {
	tool := func(name, says string, tokens int) contract.MCPTool {
		return contract.MCPTool{Name: name, Description: says, Tokens: tokens}
	}
	github := contract.MCPServerInfo{Name: "github", Kind: contract.MCPKindStdio, State: contract.MCPStateConnected, Tools: []contract.MCPTool{
		tool("search_code", "Searches the code of a repository", 388), tool("get_file_contents", "Reads a file of a repository", 306),
		tool("list_pull_requests", "Lists the pull requests of a repository", 410), tool("create_pull_request", "Opens a pull request", 890),
		tool("create_issue", "Opens an issue in a repository", 392), tool("merge_pull_request", "Merges a pull request", 310),
		tool("add_issue_comment", "Comments on an issue", 240), {Name: "delete_repository", Description: "Deletes a repository", Tokens: 150, Disabled: true}}}
	figma := contract.MCPServerInfo{Name: "figma", Kind: contract.MCPKindHTTP, State: contract.MCPStateConnected, Tools: []contract.MCPTool{
		tool("get_design", "Reads a frame of a design file", 500), tool("get_image", "Renders a frame as an image", 360), tool("list_components", "Lists the components of a design file", 590)}}
	told := func(info contract.MCPServerInfo) contract.SessionMCPServer {
		server := contract.SessionMCPServer{MCPServerInfo: info, Told: map[string]int{}}
		for _, tool := range info.Tools {
			if !tool.Disabled {
				server.Told[tool.Name] = tool.Tokens
			}
		}
		return server
	}
	first := told(github)
	first.Process = &contract.MCPProcess{PID: 4128, MemoryBytes: 84 << 20, CPUPercent: 2.1}
	return []contract.SessionMCPServer{
		first, told(figma),
		{Name: "tracker", Kind: contract.MCPKindHTTP, State: contract.MCPStateFailed, Error: "mcp tracker: the server answered 401"},
		{Name: "browser", Kind: contract.MCPKindStdio, State: contract.MCPStateIdle, Tools: []contract.MCPTool{{Name: "open"}, {Name: "click"}, {Name: "read"}}, Off: true},
	}
}

// serverCall is one call of a server's tool in a fixture.
type serverCall struct {
	tool string
	took time.Duration
}

// serverCalls are the calls of the sample: 14 of github and 3 of figma.
func serverCalls() []serverCall {
	repeat := func(n int, tool string, took time.Duration) []serverCall {
		return slices.Repeat([]serverCall{{tool, took}}, n)
	}
	return slices.Concat(
		repeat(8, "github.search_code", 1400*time.Millisecond), repeat(4, "github.get_file_contents", 600*time.Millisecond),
		repeat(1, "github.list_pull_requests", 1900*time.Millisecond), repeat(1, "github.create_issue", 900*time.Millisecond),
		repeat(2, "figma.get_design", 4100*time.Millisecond), repeat(1, "figma.get_image", 3200*time.Millisecond))
}

// serverEvents are the Events of a conversation that made calls, with the
// parts of the request after them.
func serverEvents(calls []serverCall, parts []core.ContextPart) []core.Event {
	var out []core.Event
	// Each header is numbered as it is made, in the order of the Events.
	var number uint64
	head := func() core.Header {
		number++
		return core.Header{SessionID: "s1", RunID: "run-1", Turn: 1, Number: number, Time: fixedNow}
	}
	reply := models.AssistantMessage("")
	reply.ID = "reply-1"
	for i, call := range calls {
		reply.ToolCalls = append(reply.ToolCalls, models.ToolCall{ID: models.ToolCallID(fmt.Sprint("c", i)), ToolID: call.tool, Arguments: []byte(`{}`)})
	}
	out = append(out, core.RunStarted{Header: head()}, core.TurnStarted{Header: head()},
		core.ReplyEnded{Header: head(), Message: reply, Model: pricedModel})
	for i, call := range calls {
		id := models.ToolCallID(fmt.Sprint("c", i))
		out = append(out,
			core.ToolEnded{Header: head(), CallID: id, ToolID: call.tool, Status: models.ToolResultStatusOK, ElapsedMS: float64(call.took.Milliseconds())},
			core.ToolResultCommitted{Header: head(), CallID: id, Status: models.ToolResultStatusOK})
	}
	return append(out, core.TurnEnded{Header: head()}, core.ContextBuilt{Header: head(), Parts: parts},
		core.RunEnded{Header: head(), Status: core.RunStatusCompleted})
}

func serverParts() []core.ContextPart {
	result, call := core.ContextPartKindToolResult, core.ContextPartKindToolCall
	return []core.ContextPart{
		{Kind: core.ContextPartKindInstruction, Tokens: 3200}, {Kind: core.ContextPartKindReply, Tokens: 9000},
		{Kind: call, Name: "github.search_code", Tokens: 400}, {Kind: result, Name: "github.search_code", Tokens: 5600},
		{Kind: result, Name: "github.get_file_contents", Tokens: 3000}, {Kind: result, Name: "github.list_pull_requests", Tokens: 500},
		{Kind: result, Name: "github.create_issue", Tokens: 400}, {Kind: result, Name: "figma.get_design", Tokens: 2600},
		{Kind: result, Name: "figma.get_image", Tokens: 700}, {Kind: result, Name: "read", Tokens: 8000},
	}
}

func foldedItems(events []core.Event) []*timeline.Item {
	state := timeline.New()
	for _, e := range events {
		state.Apply(e)
	}
	return state.Items()
}

// What a server takes is its definitions the model was told and the calls and
// results still in the context, and nothing of Gotato's own tools.
func TestMCPUsesAddUpByServerAndTool(t *testing.T) {
	uses := mcpUsesOf(sessionServers(), &timeline.Contents{Parts: serverParts()}, foldedItems(serverEvents(serverCalls(), nil)))
	sum := 0
	for _, use := range uses.servers {
		sum += use.tokens
	}
	if uses.total != 17586 || sum != uses.total {
		t.Fatalf("total %d and %d by server, want 17586", uses.total, sum)
	}
	if github := uses.servers["github"]; github.tokens != 12836 || github.calls != 14 || github.averageText() != "1.2s avg" {
		t.Errorf("github = %+v, %s", github, github.averageText())
	}
	if search := uses.tools["github.search_code"]; search.tokens != 6388 || search.calls != 8 || search.color != uses.servers["github"].color {
		t.Errorf("search_code = %+v", search)
	}
	// A server with many tools is told of by one line, which is no tool's.
	grouped := []contract.SessionMCPServer{{Name: "big", State: contract.MCPStateConnected, Tools: []contract.MCPTool{{Name: "one", Tokens: 9000}}, Told: map[string]int{"": 30}}}
	if uses := mcpUsesOf(grouped, &timeline.Contents{}, nil); uses.total != 30 || len(uses.tools) != 0 {
		t.Errorf("a server told of by one line = %+v", uses)
	}
	// The Daemon estimates a definition, and the Context's rate sizes it like the rest.
	if uses := mcpUsesOf(grouped, &timeline.Contents{Rate: 2, Parts: serverParts()}, nil); uses.servers["big"].tokens != 60 || uses.servers["figma"].tokens != 3300 {
		t.Errorf("at 2 tokens for an estimated one the servers take %+v", uses.servers)
	}
}

func TestAServersRowSaysHowItStands(t *testing.T) {
	servers := sessionServers()
	uses := mcpUsesOf(servers, &timeline.Contents{Parts: serverParts()}, foldedItems(serverEvents(serverCalls(), nil)))
	disabled := contract.SessionMCPServer{Name: "old", Disabled: true, State: contract.MCPStateOff, Tools: []contract.MCPTool{{Name: "a"}}}
	idle := contract.SessionMCPServer{Name: "new", Kind: contract.MCPKindStdio, State: contract.MCPStateIdle}
	for _, c := range []struct {
		server contract.SessionMCPServer
		want   mcpLine
	}{
		{servers[0], mcpLine{key: "github", name: "github", state: contract.MCPStateConnected, under: "Connected · 7 of 8 tools", color: uses.servers["github"].color, on: true,
			counted: true, context: [2]string{"73%", "12.8k tokens"}, calls: [2]string{"14 calls", "1.2s avg"}, process: [2]string{"84 MB", "2% CPU"}}},
		{servers[1], mcpLine{key: "figma", name: "figma", state: contract.MCPStateConnected, under: "Connected · 3 of 3 tools", color: uses.servers["figma"].color, on: true,
			counted: true, context: [2]string{"27%", "4.8k tokens"}, calls: [2]string{"3 calls", "3.8s avg"}, process: [2]string{"Remote"}}},
		{servers[2], mcpLine{key: "tracker", name: "tracker", under: "Connection failed", tip: "The server answered 401", state: contract.MCPStateFailed,
			color: uses.servers["tracker"].color, on: true}},
		{servers[3], mcpLine{key: "browser", name: "browser", under: "Off · 3 tools", state: contract.MCPStateOff}},
		{disabled, mcpLine{key: "old", name: "old", under: "Off in Settings · 1 tool", state: contract.MCPStateOff, fixed: true}},
		{idle, mcpLine{key: "new", name: "new", state: contract.MCPStateIdle, under: "Idle", on: true, counted: true,
			context: [2]string{"0%", "0 tokens"}, calls: [2]string{"Not called"}, process: [2]string{"Not running"}}},
	} {
		if got := serverLine(c.server, uses); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.server.Name, got, c.want)
		}
	}
	// One that left Settings shows while the context holds something of it.
	left := serverLines(servers[1:], uses)
	if last := left[len(left)-1]; last.name != "github" || last.under != "Not in Settings" || !last.fixed || last.calls[0] != "14 calls" {
		t.Errorf("the server that left Settings = %+v", last)
	}
}

// The tools are one list by what they take, with those not called yet, and
// without the tools of a server that is off or failed.
func TestTheToolsAreOneListByTheirContext(t *testing.T) {
	servers := sessionServers()
	lines := toolLines(servers, mcpUsesOf(servers, &timeline.Contents{Parts: serverParts()}, foldedItems(serverEvents(serverCalls(), nil))))
	var names []string
	for _, line := range lines {
		names = append(names, line.name)
	}
	want := "search_code get_file_contents get_design get_image list_pull_requests create_pull_request create_issue list_components merge_pull_request add_issue_comment"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("tools = %s\n want %s", got, want)
	}
	if first := lines[0]; first.under != "Searches the code of a repository" || first.context != [2]string{"36%", "6.4k tokens"} || first.calls != [2]string{"8 calls", "1.4s avg"} {
		t.Errorf("the first tool = %+v", first)
	}
}

func TestTheAverageOfTheCalls(t *testing.T) {
	for want, use := range map[string]mcpUse{
		"": {calls: 2}, "<1 ms avg": {ended: 2, took: time.Millisecond}, "40 ms avg": {ended: 2, took: 80 * time.Millisecond},
		"12.0s avg": {ended: 2, took: 24 * time.Second}, "2m 05s avg": {ended: 1, took: 125 * time.Second},
	} {
		if got := use.averageText(); got != want {
			t.Errorf("%d calls in %s average %q, want %q", use.ended, use.took, got, want)
		}
	}
}
