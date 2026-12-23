package window

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpSessionRig opens the MCP page of a conversation on a fake Daemon.
func mcpSessionRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.session = sessionServers()
	for _, server := range r.daemon.mcp.session {
		r.daemon.mcp.list.Servers = append(r.daemon.mcp.list.Servers, server.MCPServerInfo)
	}
	r.daemon.mcp.mu.Unlock()
	r.app.convs.sessions.Set([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	for _, e := range serverEvents(serverCalls(), serverParts()) {
		r.feed(e)
	}
	r.app.cards.openCard(cardMCP)
	r.until("the servers of the conversation", func() bool { return r.shows("github") && r.shows("12.8k tokens") })
	return r
}

// The card opens the servers of the conversation and not Settings; the switch
// there counts for this conversation alone.
func TestTheMCPCardOpensTheServersOfTheConversation(t *testing.T) {
	r := mcpSessionRig(t)
	if r.app.panes.settingsShown.Peek() || !r.app.panes.showsContext() {
		t.Fatal("the card opened Settings")
	}
	for _, want := range []string{"17.6k", "Connected · 7 of 8 tools", "84 MB", "2% CPU", "Remote", "Connection failed", "Off · 3 tools", "Manage in Settings"} {
		if !r.shows(want) {
			t.Errorf("missing %q in %q", want, r.tt.Texts())
		}
	}
	servers, _ := r.tt.Find("Servers")
	r.clickNamed("figma in this conversation")
	r.until("figma off", func() bool {
		return r.shows("Off · 3 of") || strings.Count(strings.Join(r.tt.Texts(), "\n"), "Off · 3 tools") == 2
	})
	// The window shows the change before the Daemon is asked for it.
	var changes []string
	r.until("the Daemon is asked", func() bool { changes, _ = r.daemon.mcp.sent(); return len(changes) > 0 })
	if !slices.Equal(changes, []string{"s1: figma off"}) {
		t.Errorf("changes = %q, want this conversation's alone", changes)
	}
	// What it left in the context still counts.
	if !r.shows("4.8k tokens") {
		t.Error("the context of a server that was turned off is not shown")
	}

	r.clickNamed("Tools")
	settle(r.tt)
	if !r.shows("search_code") || !r.shows("Searches the code of a repository") || r.shows("Process") || r.shows("Manage in Settings") {
		t.Errorf("the tools show %q", r.tt.Texts())
	}
	if now, _ := r.tt.Find("Servers"); now.Y != servers.Y {
		t.Errorf("the tabs moved from %v to %v", servers.Y, now.Y)
	}
	r.clickNamed("Servers")
	settle(r.tt)
	r.clickNamed("Manage in Settings")
	settle(r.tt)
	if !r.app.panes.settingsShown.Peek() || r.app.panes.settingsPage.Peek() != pageMCP {
		t.Error("Manage in Settings did not open the page of the connections")
	}
}

// A change the Daemon refuses is said, and the switch goes back.
func TestARefusedMCPSwitchGoesBack(t *testing.T) {
	r := mcpSessionRig(t)
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.refuse = "the conversation is running elsewhere"
	r.daemon.mcp.mu.Unlock()
	r.clickNamed("github in this conversation")
	r.until("the refusal", func() bool { return r.shows("The server could not be changed") })
	if !r.shows("Connected · 7 of 8 tools") {
		t.Errorf("the server shows as off: %q", r.tt.Texts())
	}
}

// The page reads again at a notice, and no more once it closed.
func TestTheMCPPageReadsWhileItIsOpen(t *testing.T) {
	r := mcpSessionRig(t)
	reads := func() int {
		r.daemon.mcp.mu.Lock()
		defer r.daemon.mcp.mu.Unlock()
		return r.daemon.mcp.reads
	}
	before := reads()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	settle(r.tt)
	r.until("a read after the notice", func() bool { return reads() > before })
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	if r.app.panes.showsContext() {
		t.Fatal("Escape left the page open")
	}
	before = reads()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	settle(r.tt)
	if after := reads(); after != before {
		t.Errorf("%d reads after the page closed", after-before)
	}
}

// mcpSessionApp is an App with the MCP page of a conversation open.
func mcpSessionApp(t *testing.T) *App {
	t.Helper()
	a, cv := usageAppWith(t, serverEvents(serverCalls(), serverParts()))
	cv.servers, cv.history.parts = sessionServers(), serverParts()
	setCatalogModels(a, func(ms []contract.ModelInfo) []contract.ModelInfo {
		for i := range ms {
			ms[i].WindowTokens = 128_000
		}
		return ms
	})
	a.panes.openInspection(inspectionTarget{card: cardMCP})
	return a
}

func TestSnapshotMCPSession(t *testing.T) {
	for name, size := range map[string]image.Point{"": {X: 1300, Y: 900}, "-narrow": {X: 760, Y: 650}} {
		snap(t, "mcp-servers"+name, size.X, size.Y, mcpSessionApp(t).View)
		snapEach(t, "mcp-tools"+name, size, mcpSessionApp(t).View, func(tt *ui.Tester) {
			settle(tt)
			if err := tt.Click("Tools"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
