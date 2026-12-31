package window

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// mcpKeyless is a file of 4 servers: one whose endpoint refused its key, one that
// failed for want of one, one that is idle with a blank key, and one that is off.
func mcpKeyless() contract.MCPServerList {
	return contract.MCPServerList{Path: "/Users/sam/.config/gotato/mcp.json", Servers: []contract.MCPServerInfo{
		{Name: "linear", Kind: contract.MCPKindHTTP, State: contract.MCPStateFailed, Key: contract.MCPKeyRefused, Error: "Unauthorized"},
		{Name: "sentry", Kind: contract.MCPKindHTTP, State: contract.MCPStateFailed, Key: contract.MCPKeyMissing, Error: "Unauthorized"},
		{Name: "notion", Kind: contract.MCPKindStdio, State: contract.MCPStateIdle, Key: contract.MCPKeyMissing},
		{Name: "figma", Kind: contract.MCPKindStdio, Disabled: true, State: contract.MCPStateOff},
	}}
}

// keyRig opens the MCP servers page on mcpKeyless, whose servers take good.
func keyRig(t *testing.T, good string) *rig {
	t.Helper()
	r := mcpRig(t, mcpKeyless())
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.goodKey = good
	r.daemon.mcp.mu.Unlock()
	return r
}

// typeKey opens the key field of a server by its button and types a key there.
func (r *rig) typeKey(button, key string) {
	r.t.Helper()
	r.click(button, func() bool { return r.app.mcp.keyOpen.Peek() != "" && r.tt.HasExactText("Cancel") })
	r.tt.Type(key)
	r.tt.Frame()
	if got := r.app.mcp.keyDraft.Peek(); got != key {
		r.t.Fatalf("the field holds %q after %q was typed", got, key)
	}
	if r.shows(key) {
		r.t.Fatalf("the key shows: %q", r.tt.Texts())
	}
}

// keysGiven is the keys the fake Daemon was given.
func (r *rig) keysGiven() []string {
	r.daemon.mcp.mu.Lock()
	defer r.daemon.mcp.mu.Unlock()
	return slices.Clone(r.daemon.mcp.keys)
}

// A server that waits for a key says so and offers to take one, in the place of
// the way to the Agent. A server that is off waits for nothing.
func TestAServerThatWaitsForAKeyOffersToTakeIt(t *testing.T) {
	r := keyRig(t, "")
	for _, want := range []string{"Key refused", "Change key of linear", "No key yet", "Add key of sentry", "Idle", "Add key of notion", "Turn on figma"} {
		if !r.tt.HasExactText(want) {
			t.Errorf("missing %q in %q", want, r.tt.Texts())
		}
	}
	for _, gone := range []string{mcpFix, "Connection failed", "Add key of figma"} {
		if r.tt.HasExactText(gone) {
			t.Errorf("the page shows %q", gone)
		}
	}
	st := standingOf(contract.MCPServerInfo{State: contract.MCPStateFailed, Key: contract.MCPKeyRefused, Error: "unauthorized"})
	if st.word != "Key refused" || st.short != "Key refused" || st.why != "Unauthorized" {
		t.Errorf("elsewhere it stands %+v", st)
	}
	if m := mcpSummaryOf(mcpKeyless()); m.failed != 2 || m.failure != "linear" || m.fault != "Key refused" {
		t.Errorf("the card counts %+v", m)
	}
}

// The key typed in the field goes to the Daemon, which connects the server with it.
// Another key that is refused leaves the row saying so, with the field closed.
func TestAKeyTypedInSettingsConnectsTheServer(t *testing.T) {
	r := keyRig(t, "good-key")
	r.typeKey("Change key of linear", "bad-key")
	if r.tt.HasExactText("Turn off linear") || !r.tt.HasExactText("Turn off sentry") || !r.tt.HasExactText("Save") {
		t.Errorf("with the field open the page shows %q", r.tt.Texts())
	}
	closed := func() bool { return r.app.mcp.keyOpen.Peek() == "" && len(r.app.mcp.list.waiting) == 0 }
	r.click("Save", closed)
	r.until("the refusal shows", func() bool { return r.tt.HasExactText("Change key of linear") })

	r.typeKey("Change key of linear", "good-key")
	r.click("Save", closed)
	r.until("linear is connected", func() bool { return r.tt.HasExactText("Connected") && !r.tt.HasExactText("Key refused") })

	r.typeKey("Add key of notion", "good-key")
	r.click("Add", closed)
	if got, want := r.keysGiven(), []string{"linear bad-key", "linear good-key", "notion good-key"}; !slices.Equal(got, want) {
		t.Errorf("the Daemon was given %q, want %q", got, want)
	}
	if got := r.app.mcp.keyDraft.Peek(); got != "" {
		t.Errorf("the page keeps the key %q", got)
	}
}

// A key that could not be saved stays in the field, so the person need not paste
// it again. One that was saved closes the field, also when the server could not be
// tried. Cancel and leaving the page forget what was typed.
func TestAKeyStaysUntilItIsSaved(t *testing.T) {
	r := keyRig(t, "good-key")
	f := &r.daemon.mcp
	set := func(refuse string, checkErr error) {
		f.mu.Lock()
		f.refuse, f.checkErr = refuse, checkErr
		f.mu.Unlock()
	}
	set("the file does not parse", nil)
	r.typeKey("Add key of sentry", "good-key")
	r.click("Add", func() bool { return r.shows("The key could not be saved: the file does not parse") })
	if r.app.mcp.keyOpen.Peek() != "sentry" || r.app.mcp.keyDraft.Peek() != "good-key" || r.app.mcp.keySaving.Peek() {
		t.Errorf("after the refusal the field is open for %q with %q", r.app.mcp.keyOpen.Peek(), r.app.mcp.keyDraft.Peek())
	}
	set("", context.DeadlineExceeded)
	r.click("Add", func() bool { return r.app.mcp.keyOpen.Peek() == "" })
	if !r.shows("Could not connect to sentry") || r.shows("could not be saved") {
		t.Errorf("the page says %q", r.tt.Texts())
	}

	r.typeKey("Change key of linear", "half")
	r.click("Cancel", func() bool { return r.app.mcp.keyOpen.Peek() == "" && r.tt.HasExactText("Turn off linear") })
	r.typeKey("Change key of linear", "half")
	r.app.panes.showPage(pageModels)
	settle(r.tt)
	if r.app.mcp.keyOpen.Peek() != "" || r.app.mcp.keyDraft.Peek() != "" {
		t.Errorf("another page left the field open for %q with %q", r.app.mcp.keyOpen.Peek(), r.app.mcp.keyDraft.Peek())
	}
	if got := r.keysGiven(); !slices.Equal(got, []string{"sentry good-key"}) {
		t.Errorf("the Daemon was given %q", got)
	}
}

// The Agent never asks for a key: both drafts send the person to Settings for it.
func TestTheDraftsKeepKeysOutOfTheConversation(t *testing.T) {
	for _, draft := range []string{mcpDraftText, mcpFixDraft("linear")} {
		if !strings.Contains(draft, "key") || !strings.Contains(draft, "I enter") || !strings.Contains(draft, "in Settings") {
			t.Errorf("the draft says %q", draft)
		}
	}
}

// The page with a key refused, one missing, and the field open for each.
func TestSnapshotMCPKeys(t *testing.T) {
	var none []string
	page := func() *App {
		a := settingsApp(pageMCP, &none, &none)
		a.mcp.list.hear(mcpKeyless())
		return a
	}
	snap(t, "settings-mcp-keys", snapWidth, snapHeight, page().View)
	for _, server := range []string{"linear", "notion"} {
		a := page()
		a.mcp.showKey(server)
		snap(t, "settings-mcp-key-"+server, snapWidth, snapHeight, a.View)
	}
	narrow := page()
	narrow.mcp.showKey("linear")
	snap(t, "settings-mcp-key-narrow", 640, 480, narrow.View)
}
