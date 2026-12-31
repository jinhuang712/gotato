package window

import (
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestMCPCardIcons(t *testing.T) {
	for name, mark := range map[string]*ui.SVG{"tools": iconWrench, "off": iconPower} {
		if unsupported := mark.Unsupported(); len(unsupported) > 0 {
			t.Errorf("%s icon uses unsupported SVG features: %v", name, unsupported)
		}
	}
}

// The card opens the servers of the conversation, which leads to Settings, and
// neither offers a repair or touches a connection.
func TestMCPOverviewLeadsToSettingsWithoutARepair(t *testing.T) {
	r := newRig(t)
	r.app.room.overviewShown.Set(true)
	r.running()
	if r.shows("MCP servers") {
		t.Fatal("empty Overview shows MCP")
	}
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list = mcpSample()
	r.daemon.mcp.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("the shared server status", func() bool { return r.shows("1/3 ready") && r.shows("tracker · Failed") })
	if r.shows(mcpFix) {
		t.Fatal("Overview offers a repair")
	}
	r.click("MCP servers card", func() bool { return r.shows("Connection failed") && r.shows("Manage in Settings") })
	if r.shows(mcpFix) {
		t.Fatal("the servers of a conversation offer a repair")
	}
	r.click("Manage in Settings", func() bool { return r.tt.HasExactText(mcpFix) && r.shows("Context usage") })
	if changes, checked := r.daemon.mcp.sent(); len(changes)+len(checked) != 0 {
		t.Fatal("opening Settings touched the connection")
	}
}

func TestMCPCardTracksEnabledToolsAndResizes(t *testing.T) {
	r := newCardRig(t)
	list := mcpSample()
	list.Servers = list.Servers[:2]
	r.app.mcp.list.hear(list)
	settle(r.tt)
	if !r.shows("2 tools enabled") || !r.shows("1/2 ready") {
		t.Fatalf("wrong totals: %q", r.tt.Texts())
	}
	for _, test := range []struct{ place, size, want string }{
		{placeSidebar, cardLarge, "github"}, {placeSidebar, cardSmall, "2 tools"}, {placeComposer, cardSmall, "1/2"},
	} {
		r.app.cards.setCard(CardPref{cardMCP, test.place, test.size})
		settle(r.tt)
		if !r.shows(test.want) {
			t.Errorf("%v missing %q in %q", test, test.want, r.tt.Texts())
		}
	}
}

// An idle server starts with the next task, so it is as ready as a connected one,
// and its tools count as it last listed them. Before any server listed its tools
// their number is not known, which is not 0.
func TestAnIdleServerIsReadyOnTheCard(t *testing.T) {
	idle := func(name string, tools ...contract.MCPTool) contract.MCPServerInfo {
		return contract.MCPServerInfo{Name: name, State: contract.MCPStateIdle, Tools: tools}
	}
	ping, pong := contract.MCPTool{Name: "ping"}, contract.MCPTool{Name: "pong", Disabled: true}
	for _, test := range []struct {
		name                       string
		servers                    []contract.MCPServerInfo
		medium, small, line, large []string
	}{
		{
			"listed before", []contract.MCPServerInfo{idle("notes", ping, pong), idle("vault")},
			[]string{"2/2 ready", "1 tool enabled"}, []string{"2", "/ 2", "1 tool"}, []string{"2/2", "1"}, []string{"2/2", "1", notKnown},
		},
		{
			"never started", []contract.MCPServerInfo{idle("notes"), idle("vault")},
			[]string{"2/2 ready", notKnown + " tools enabled"}, []string{"2", notKnown + " tools"}, []string{"2/2", notKnown}, []string{"2/2", notKnown},
		},
		{
			"connected with no tools", []contract.MCPServerInfo{{Name: "notes", State: contract.MCPStateConnected}},
			[]string{"1/1 ready", "0 tools enabled"}, []string{"1", "0 tools"}, []string{"1/1", "0"}, []string{"1/1", "0"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newCardRig(t)
			r.app.mcp.list.hear(contract.MCPServerList{Servers: test.servers})
			for _, look := range []struct {
				place, size string
				want        []string
			}{
				{placeSidebar, cardMedium, test.medium}, {placeSidebar, cardSmall, test.small},
				{placeComposer, cardSmall, test.line}, {placeSidebar, cardLarge, test.large},
			} {
				r.app.cards.setCard(CardPref{cardMCP, look.place, look.size})
				settle(r.tt)
				for _, want := range look.want {
					if !r.tt.HasExactText(want) {
						t.Errorf("%s %s misses %q in %q", look.place, look.size, want, r.tt.Texts())
					}
				}
			}
		})
	}
}

// A server that is off for the open conversation is off on its card, and in no
// other conversation's.
func TestMCPCardFollowsTheSwitchOfItsConversation(t *testing.T) {
	r := newCardRig(t)
	r.app.mcp.list.hear(mcpSample())
	r.app.cards.setCard(CardPref{cardMCP, placeSidebar, cardLarge})
	settle(r.tt)
	if !r.shows("1/3") || !r.shows("Connected") {
		t.Fatalf("the card shows %q", r.tt.Texts())
	}
	switched := func(id string, off ...string) {
		sessions := slices.Clone(r.app.convs.sessions.Peek())
		for i := range sessions {
			if sessions[i].ID == id {
				sessions[i].MCPOff = off
			}
		}
		r.app.convs.sessions.hear(sessions)
		settle(r.tt)
	}
	switched(r.app.convs.currentID(), "github")
	if !r.shows("0/3") || r.shows("Connected") {
		t.Errorf("with github off here the card shows %q", r.tt.Texts())
	}
	if r.app.mcp.list.Peek().Servers[0].State != contract.MCPStateConnected {
		t.Error("the switch of a conversation changed the shared list")
	}
	switched(r.app.convs.currentID())
	if !r.shows("1/3") {
		t.Errorf("with github on again the card shows %q", r.tt.Texts())
	}
}

// A wide server name, the four states and different digit widths all
// share the same columns in the sidebar and above the composer.
func TestMCPCardColumnAlignment(t *testing.T) {
	for _, place := range cardPlaces {
		t.Run(place, func(t *testing.T) {
			r := newCardRig(t)
			// Only the MCP card should have a Tools column in this fixture.
			r.put(placeSidebar, cardSmall)
			list := mcpPictured()
			list.Servers[0].Name = "production-observability-tools"
			list.Servers[0].Tools = make([]contract.MCPTool, 128)
			list.Servers = append(list.Servers,
				contract.MCPServerInfo{Name: "vault", State: contract.MCPStateConnected, Tools: make([]contract.MCPTool, 12)},
				contract.MCPServerInfo{Name: "calendar", State: contract.MCPStateIdle})
			r.app.mcp.list.hear(list)
			r.app.cards.setCard(CardPref{cardMCP, place, cardLarge})
			settle(r.tt)
			title, state, tools := r.mustFind("MCP servers"), r.mustFind("4/6"), r.mustFind("Tools")
			for _, text := range []string{"Connected", "Off", "Failed", "Idle"} {
				if r.mustFind(text).X != state.X {
					t.Errorf("%q is outside the state column", text)
				}
			}
			right := func(box ui.Rect) float32 { return box.X + box.W }
			for _, row := range []struct{ name, count string }{
				{list.Servers[0].Name, "128"}, {"figma", "3"}, {"vault", "12"},
			} {
				name, count := r.mustFind(row.name), r.mustFind(row.count)
				sameLine := math.Abs(float64(name.Center().Y-count.Center().Y)) <= 1
				if !sameLine || name.X+cardIconSlot != title.X || right(name) >= state.X || right(count) != right(tools) {
					t.Errorf("misaligned server %v and tool count %v, header %v %v %v", name, count, title, state, tools)
				}
			}
		})
	}
}

func TestMCPCompactCardsCountFailures(t *testing.T) {
	r := newCardRig(t)
	list := mcpSample()
	list.Servers = append(list.Servers, contract.MCPServerInfo{Name: "vault", State: contract.MCPStateFailed})
	r.app.mcp.list.hear(list)
	settle(r.tt)
	if !r.shows("2 servers failed") {
		t.Fatalf("medium card hides the second failure: %q", r.tt.Texts())
	}
	r.app.cards.setCard(CardPref{cardMCP, placeSidebar, cardSmall})
	settle(r.tt)
	if !r.shows("2 failed") {
		t.Fatalf("failed connections are hidden: %q", r.tt.Texts())
	}
}

func TestSnapshotMCPOverview(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	a.mcp.list.hear(mcpPictured())
	a.room.overviewShown.Set(true)
	snap(t, "settings-mcp-overview", snapWidth+overviewWidth, snapHeight, a.View)
}
