package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A server that is on and not started yet is idle, in the same word on the card, on
// the page of a conversation and in Settings.
func TestAnIdleServerIsIdleEverywhere(t *testing.T) {
	list := contract.MCPServerList{Servers: []contract.MCPServerInfo{
		{Name: "notes", Kind: contract.MCPKindStdio, State: contract.MCPStateIdle, Tools: []contract.MCPTool{{Name: "find", Tokens: 9}}},
	}}
	r := mcpRig(t, list)
	if !r.tt.HasExactText("Idle") || !r.tt.HasExactText("Turn off") || r.tt.HasExactText("Connect") {
		t.Errorf("Settings shows %q", r.tt.Texts())
	}
	st := standingOf(list.Servers[0])
	if line := serverLine(contract.SessionMCPServer{MCPServerInfo: list.Servers[0]}, mcpUses{}); st.short != "Idle" || line.under != "Idle · 1 of 1 tool" {
		t.Errorf("the card says %q and the page %q", st.short, line.under)
	}
}

// A server that one conversation turned off is off there, whatever became of its
// connection, and the list of the others is left alone.
func TestAServerOffForAConversationIsOffThere(t *testing.T) {
	server := contract.MCPServerInfo{Name: "tracker", State: contract.MCPStateFailed, Error: "the server answered 401"}
	all := contract.MCPServerList{Servers: []contract.MCPServerInfo{server}}
	here := mcpSummaryOf(withOff(all, []string{"tracker"}))
	if here.failed != 0 || mcpSummaryOf(all).failure != "tracker" {
		t.Errorf("counted here %+v, everywhere %+v", here, mcpSummaryOf(all))
	}
	if st := standingIn(contract.SessionMCPServer{MCPServerInfo: server, Off: true}); st.word != "Off" || st.why != "" {
		t.Errorf("it stands %+v", st)
	}
	if st := standingOf(server); st.why != "The server answered 401" {
		t.Errorf("it failed because %q", st.why)
	}
}
