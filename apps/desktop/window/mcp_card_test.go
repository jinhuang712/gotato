package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestMCPOverviewOpensSettingsWithoutRetry(t *testing.T) {
	r := newRig(t)
	r.app.overviewShown.Set(true)
	r.running()
	if r.shows("MCP servers") {
		t.Fatal("empty Overview shows MCP")
	}
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list = mcpSample()
	r.daemon.mcp.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("the shared server status", func() bool { return r.shows("1 connected") && r.shows("tracker · Failed") })
	if r.shows("Retry") {
		t.Fatal("Overview offers Retry")
	}
	r.click("MCP servers card", func() bool { return r.tt.HasExactText("Retry") && r.shows("Context usage") })
	if changes, checked := r.daemon.mcp.sent(); len(changes)+len(checked) != 0 {
		t.Fatal("opening Settings touched the connection")
	}
}

func TestMCPCardTracksEnabledToolsAndResizes(t *testing.T) {
	r := newCardRig(t)
	list := mcpSample()
	list.Servers = list.Servers[:2]
	r.app.mcp.list.Set(list)
	settle(r.tt)
	if !r.shows("2 tools enabled") || !r.shows("1 connected") {
		t.Fatalf("wrong totals: %q", r.tt.Texts())
	}
	for _, test := range []struct{ place, size, want string }{
		{placeSidebar, cardLarge, "github"}, {placeSidebar, cardSmall, "Connected"}, {placeComposer, cardSmall, "MCP · 1 connected"},
	} {
		r.app.setCard(CardPref{cardMCP, test.place, test.size})
		settle(r.tt)
		if !r.shows(test.want) {
			t.Errorf("%v missing %q in %q", test, test.want, r.tt.Texts())
		}
	}
}

func TestSnapshotMCPOverview(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.mcp.list.Set(mcpPictured())
	a.overviewShown.Set(true)
	snap(t, "settings-mcp-overview", snapWidth+overviewWidth, snapHeight, a.View)
}
