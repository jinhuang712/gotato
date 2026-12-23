package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The current configuration contributes enabled tool definitions once.
// A cached listing on a disconnected server contributes nothing.
func TestMCPContextIsReadOnlyAndFollowsConnections(t *testing.T) {
	list := mcpSample()
	list.Servers[1].Tools = list.Servers[0].Tools
	list.Servers[2].Tools = list.Servers[0].Tools
	list.Servers = append(list.Servers, contract.MCPServerInfo{Name: "other", State: contract.MCPStateConnected, Tools: []contract.MCPTool{{Name: "search_code", Tokens: 120}}})
	r := mcpRig(t, list)
	r.click("Context usage", func() bool {
		return r.shows("Enabled tool definitions") && r.shows("≈ 800 tokens") && r.shows("680") && r.shows("120")
	})
	if r.shows("tracker") || r.shows("notes") || r.shows("Connected") {
		t.Fatalf("unexpected context rows: %q", r.tt.Texts())
	}
	r.click("By tool", func() bool { return r.shows("github.create_issue") && r.shows("other.search_code") })
	if !r.above("github.create_issue", "github.search_code") || r.shows("delete_repository") || r.shows("search_code on") {
		t.Fatalf("unexpected tools: %q", r.tt.Texts())
	}
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list.Servers = nil
	r.daemon.mcp.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("empty estimate", func() bool { return r.shows("≈ 0") && !r.shows("search_code") })
	r.click("Back to MCP servers", func() bool { return r.shows(mcpAsk) })
	if changes, checked := r.daemon.mcp.sent(); len(changes)+len(checked) != 0 {
		t.Fatal("reading context modified connections")
	}
}

func TestMCPContextShowsTheSelectedModelsWindowWhenKnown(t *testing.T) {
	r := mcpRig(t, mcpPictured())
	catalog := r.app.catalog.Peek()
	for i := range catalog.Models {
		catalog.Models[i].WindowTokens = 200_000
	}
	r.app.catalog.hear(catalog)
	if !r.tt.HasExactText("All 3 tools enabled") || !r.tt.HasExactText("≈ 5,036 tokens") {
		t.Fatalf("missing summary on main list: %q", r.tt.Texts())
	}
	r.click("Context usage", func() bool { return r.shows("≈ 5,036 tokens") && r.shows("2.5% of 200k") })
	if !r.shows("2,996") || !r.shows("2,040") {
		t.Fatalf("the totals differ: %q", r.tt.Texts())
	}
	catalog.Models = nil
	r.app.catalog.hear(catalog)
	settle(r.tt)
	if r.shows("% of") || !r.shows("≈ 5,036") {
		t.Fatalf("estimate without model window: %q", r.tt.Texts())
	}
}
