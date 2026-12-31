package window

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// fakeMCP is the part of the fake Daemon that keeps MCP servers, as the real
// one does: a server turned off gives no tools, and a check connects one and
// lists a tool.
type fakeMCP struct {
	unmounted bool
	listReads int
	reading   chan context.Context
	mu        sync.Mutex
	list      contract.MCPServerList
	changes   []string
	checked   []string
	// keys are the keys it was given, and goodKey the one that a server which
	// waits for a key takes; it refuses any other.
	keys    []string
	goodKey string
	// refuse is the reason the fake refuses every change with, when set.
	refuse            string
	checkErr, listErr error
	// session is the servers as the open conversation has them, and reads
	// counts how often it was asked for.
	session []contract.SessionMCPServer
	reads   int
	// slow holds back the answer of each such read until it is closed, when set.
	slow chan struct{}
}

// at is the place of a server in the list, or -1. The caller holds mu.
func (f *fakeMCP) at(name string) int {
	return slices.IndexFunc(f.list.Servers, func(s contract.MCPServerInfo) bool { return s.Name == name })
}

// sent is what the fake was sent: the changes, and the names checked.
func (f *fakeMCP) sent() (changes, checked []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.changes), slices.Clone(f.checked)
}

func (d *fakeDaemon) MCPServers(ctx context.Context) (contract.MCPServerList, error) {
	f := &d.mcp
	f.mu.Lock()
	f.listReads++
	if started := f.reading; started != nil {
		f.reading = nil
		f.mu.Unlock()
		started <- ctx
		<-ctx.Done()
		return mcpSample(), nil
	}
	defer f.mu.Unlock()
	if f.listErr != nil {
		return contract.MCPServerList{}, f.listErr
	}
	out := f.list
	out.Servers = slices.Clone(f.list.Servers)
	return out, nil
}

func (d *fakeDaemon) ChangeMCPServer(_ context.Context, name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	f := &d.mcp
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" {
		return contract.MCPServerInfo{}, &client.Error{Code: string(models.CodeInvalidArgument), Message: f.refuse}
	}
	at := f.at(name)
	if at < 0 {
		return contract.MCPServerInfo{}, nil
	}
	s := &f.list.Servers[at]
	if len(c.Tools) != 0 {
		panic("Settings tried to change an individual tool")
	}
	if c.Key != nil {
		f.keys = append(f.keys, name+" "+*c.Key)
		s.State, s.Key, s.Error = contract.MCPStateIdle, "", ""
		if *c.Key != f.goodKey {
			s.Key = contract.MCPKeyRefused
		}
		return *s, nil
	}
	if c.Disabled == nil {
		return *s, nil
	}
	s.Disabled, s.State = *c.Disabled, contract.MCPStateIdle
	word := " on"
	if s.Disabled {
		s.State, word = contract.MCPStateOff, " off"
		s.Tools = nil
	}
	f.changes = append(f.changes, name+word)
	return *s, nil
}

func (d *fakeDaemon) CheckMCPServer(_ context.Context, name string) (contract.MCPServerInfo, error) {
	f := &d.mcp
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checked = append(f.checked, name)
	if f.checkErr != nil {
		return contract.MCPServerInfo{}, f.checkErr
	}
	at := f.at(name)
	if at < 0 {
		return contract.MCPServerInfo{}, nil
	}
	s := &f.list.Servers[at]
	if s.Key == contract.MCPKeyRefused {
		s.State, s.Error = contract.MCPStateFailed, "Unauthorized"
		return *s, nil
	}
	s.State, s.Error = contract.MCPStateConnected, ""
	s.Tools = []contract.MCPTool{{Name: "ping", Description: "Answers pong.", Tokens: 40}}
	s.Tokens = 10
	return *s, nil
}

// mcpSample is a file of 3 servers: one connected with 2 tools and a key in
// its environment, one turned off, and one over HTTP that failed.
func mcpSample() contract.MCPServerList {
	return contract.MCPServerList{Path: "/Users/sam/.config/gotato/mcp.json", Servers: []contract.MCPServerInfo{
		{Name: "github", Kind: contract.MCPKindStdio, Command: "npx", Args: []string{"-y", "github-mcp"}, EnvNames: []string{"GITHUB_TOKEN"},
			State: contract.MCPStateConnected, Tokens: 20, Tools: []contract.MCPTool{
				{Name: "create_issue", Description: "Opens an issue in a repository.", Tokens: 412},
				{Name: "search_code", Description: "Searches the code of a repository.", Tokens: 268},
				{Name: "delete_repository", Description: "Deletes a repository for good.", Tokens: 150, Disabled: true}}},
		{Name: "notes", Kind: contract.MCPKindStdio, Command: "notes-mcp", Disabled: true, State: contract.MCPStateOff},
		{Name: "tracker", Kind: contract.MCPKindHTTP, URL: "https://tracker.example/mcp", HeaderNames: []string{"Authorization"},
			State: contract.MCPStateFailed, Error: "the server answered 401"},
	}}
}

// mcpRig opens the MCP servers page of a window on a fake Daemon that keeps
// the servers of list.
func mcpRig(t *testing.T, list contract.MCPServerList) *rig {
	t.Helper()
	r := newRig(t)
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list = list
	r.daemon.mcp.mu.Unlock()
	r.app.opener.open = func(string) {}
	r.app.panes.showPage(pageMCP)
	want := mcpAsk
	if len(list.Servers) > 0 {
		want = list.Servers[len(list.Servers)-1].Name
	}
	r.until("the MCP servers page shows", func() bool { return r.shows(want) })
	return r
}

// The list never unfolds, and only Settings can change a connection.
func TestTheMCPPageSaysHowEachServerStands(t *testing.T) {
	r := mcpRig(t, mcpSample())
	for _, want := range []string{
		"github", "2 of 3 tools enabled", "Connected", "Turn off", "notes", "Off", "Turn on",
		"tracker", "Connection failed", mcpFix, "Context usage", "≈ 680 tokens", mcpAsk,
	} {
		if !r.tt.HasExactText(want) {
			t.Errorf("missing %q in %q", want, r.tt.Texts())
		}
	}
	if !r.above("github", "2 of 3 tools enabled") || !r.above("tracker", "Context usage") || !r.above("Context usage", mcpAsk) {
		t.Fatal("counts should sit below their server and actions below the list")
	}
	for _, hidden := range []string{"create_issue", "GITHUB_TOKEN", "npx", "Open mcp.json", "https://tracker.example"} {
		if r.shows(hidden) {
			t.Errorf("the server list exposed %q", hidden)
		}
	}
	for _, gone := range []string{"Retry", "Connect"} {
		if r.tt.HasExactText(gone) {
			t.Errorf("the page still offers %s", gone)
		}
	}
}

// A server that failed is the Agent's to repair: the button beside it opens a
// new conversation whose composer names the server and the command, and neither
// the reason, which can quote an address, nor any change goes with it.
func TestTheAgentIsAskedToFixAServer(t *testing.T) {
	r := mcpRig(t, mcpSample())
	if err := r.tt.Click("Fix tracker with the agent"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	draft := r.app.draft.Peek()
	if r.app.panes.shown() == paneSettings || !strings.Contains(draft, "tracker") || !strings.Contains(draft, "gotato config mcp") {
		t.Errorf("asking left Settings shown %v with the draft %q", r.app.panes.shown() == paneSettings, draft)
	}
	if strings.Contains(draft, "401") {
		t.Errorf("the draft quotes the failure: %q", draft)
	}
	if changes, checked := r.daemon.mcp.sent(); len(changes)+len(checked) != 0 {
		t.Errorf("asking changed %q and checked %q", changes, checked)
	}
}

// What is wrong in the file is said on the page, and the servers that are
// right still show.
func TestTheMCPPageSaysWhatIsWrongInTheFile(t *testing.T) {
	list := mcpSample()
	list.Problems = []contract.Problem{{Path: list.Path, Why: `"old" has neither a command nor a url`}}
	r := mcpRig(t, list)
	if !r.tt.HasExactText(`mcp.json: "old" has neither a command nor a url.`) || !r.tt.HasExactText("github") {
		t.Errorf("the page shows %q", r.tt.Texts())
	}
}

// The page changes a server by its connection button. Turned off, the server is
// off on the Daemon; turned on, it is connected at once, so its line says
// how many tools it has. A change the Daemon refuses is said and not shown as
// made.
func TestTheMCPButtonTurnsAServerOffAndOn(t *testing.T) {
	r := mcpRig(t, mcpSample())
	// The action must be visible and clickable before any pointer movement.
	status, hasStatus := r.tt.Find("Connected")
	action, hasAction := r.tt.Find("Turn off")
	if !hasStatus || !hasAction || action.X < status.X+status.W || action.Y >= status.Y+status.H || status.Y >= action.Y+action.H {
		t.Fatalf("expected Connected beside Turn off at rest: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Turn off"); err != nil {
		t.Fatal(err)
	}
	r.until("github is off", func() bool {
		changes, _ := r.daemon.mcp.sent()
		return len(changes) == 1 && r.tt.HasExactText("Turn on github") && r.tt.HasExactText("≈ 0 tokens") && len(r.app.mcp.list.waiting) == 0
	})
	back, ok := r.tt.Find("Turn on")
	if !ok || back.Center() != action.Center() {
		t.Fatalf("Turn on did not replace Turn off in place: %v vs %v", back, action)
	}
	r.click("Turn on", func() bool {
		return r.tt.HasExactText("1 tool enabled") && r.tt.HasExactText("Turn off github") && len(r.app.mcp.list.waiting) == 0
	})
	if changes, checked := r.daemon.mcp.sent(); !slices.Equal(changes, []string{"github off", "github on"}) || !slices.Equal(checked, []string{"github"}) {
		t.Fatalf("the Daemon was sent the changes %q and the checks %q", changes, checked)
	}

	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.refuse = "the file does not parse"
	r.daemon.mcp.mu.Unlock()
	if err := r.tt.Click("Turn off tracker"); err != nil {
		t.Fatal(err)
	}
	r.until("the refusal shows", func() bool { return r.shows("The server could not be changed: the file does not parse") })
	if r.app.mcp.list.Peek().Servers[2].Disabled {
		t.Error("a refused change is shown as made")
	}
	if changes, _ := r.daemon.mcp.sent(); len(changes) != 2 {
		t.Errorf("the Daemon took the refused change: %q", changes)
	}
}

// Any other change is the Agent's: the last row opens a new conversation
// whose composer asks for it and names the command that makes it, not the file,
// also on a page with no server.
func TestTheMCPPageAsksTheAgentForAnyOtherChange(t *testing.T) {
	for _, list := range []contract.MCPServerList{mcpSample(), {}} {
		r := mcpRig(t, list)
		if len(list.Servers) == 0 && (r.shows("Open mcp.json") || r.shows("Context usage")) {
			t.Errorf("the empty page offers actions without a server: %q", r.tt.Texts())
		}
		if err := r.tt.Click(mcpAsk); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		draft := r.app.draft.Peek()
		if r.app.panes.shown() == paneSettings || !strings.Contains(draft, "MCP server") || !strings.Contains(draft, "gotato config mcp") || strings.Contains(draft, contract.MCPFile) {
			t.Errorf("asking the Agent left Settings shown %v with the draft %q", r.app.panes.shown() == paneSettings, draft)
		}
	}
}

// A change of the file by the Agent or another Client shows on the page.
func TestTheMCPPageFollowsTheDaemonsNotice(t *testing.T) {
	r := mcpRig(t, mcpSample())
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list.Servers = r.daemon.mcp.list.Servers[:1]
	r.daemon.mcp.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("the servers that left are gone", func() bool { return !r.tt.HasExactText("tracker") && r.tt.HasExactText("github") })
}

// The list and both read-only breakdowns, with an empty state.
func TestSnapshotMCPServers(t *testing.T) {
	var none []string
	page := func() *App {
		a := settingsApp(pageMCP, &none, &none)
		catalog := a.catalog.Peek()
		for i := range catalog.Models {
			catalog.Models[i].WindowTokens = 200_000
		}
		a.catalog.hear(catalog)
		a.mcp.list.hear(mcpPictured())
		return a
	}
	snap(t, "settings-mcp-listed", snapWidth, snapHeight, page().View)
	small := page()
	list := mcpPictured()
	list.Servers[0].Name = "design-system-production-reader"
	small.mcp.list.hear(list)
	snap(t, "settings-mcp-narrow", 640, 480, small.View)
	small.panes.showPage(pageMCPUse)
	snap(t, "settings-mcp-narrow-usage", 640, 480, small.View)
	for i, name := range []string{"by-server", "by-tool"} {
		a := page()
		a.panes.showPage(pageMCPUse)
		a.mcp.by.Set(i)
		snap(t, "settings-mcp-"+name, snapWidth, snapHeight, a.View)
	}
	snap(t, "settings-mcp-empty", snapWidth, snapHeight, settingsApp(pageMCP, &none, &none).View)
}

// mcpPictured is a file of 4 servers with tools of the sizes servers have,
// for the pictures of the page.
func mcpPictured() contract.MCPServerList {
	tool := func(name, does string, tokens int) contract.MCPTool {
		return contract.MCPTool{Name: name, Description: does, Tokens: tokens}
	}
	removed := tool("delete_repository", "Deletes a repository for good.", 150)
	removed.Disabled = true
	return contract.MCPServerList{Path: "/Users/sam/.config/gotato/mcp.json", Servers: []contract.MCPServerInfo{
		{Name: "github", Kind: contract.MCPKindStdio, Command: "npx", Args: []string{"-y", "github-mcp"}, EnvNames: []string{"GITHUB_TOKEN"},
			State: contract.MCPStateConnected, Tokens: 64, Tools: []contract.MCPTool{
				tool("create_issue", "Opens an issue in a repository.", 412), tool("search_code", "Searches the code of a repository.", 268),
				tool("get_file_contents", "Reads a file of a repository.", 356), tool("list_pull_requests", "Lists the pull requests of a repository.", 520),
				tool("create_pull_request", "Opens a pull request.", 890), tool("add_issue_comment", "Comments on an issue.", 240),
				tool("merge_pull_request", "Merges a pull request.", 310), removed}},
		{Name: "figma", Kind: contract.MCPKindHTTP, URL: "https://figma.example/mcp", HeaderNames: []string{"Authorization"},
			State: contract.MCPStateConnected, Tokens: 30, Tools: []contract.MCPTool{
				tool("get_file", "Reads a design file.", 1240), tool("get_comments", "Reads the comments of a file.", 340), tool("export_image", "Exports a frame as an image.", 460)}},
		{Name: "notes", Kind: contract.MCPKindStdio, Command: "notes-mcp", Disabled: true, State: contract.MCPStateOff},
		{Name: "tracker", Kind: contract.MCPKindHTTP, URL: "https://tracker.example/mcp", HeaderNames: []string{"Authorization"},
			State: contract.MCPStateFailed, Error: "the server answered 401"},
	}}
}

// The file can change before a connection fails. A broken follow-up read
// must not hide that outcome or leave an old load error after recovery.
func TestMCPConnectKeepsSavedStateWhenCheckFails(t *testing.T) {
	r := mcpRig(t, mcpSample())
	f := &r.daemon.mcp
	f.mu.Lock()
	f.checkErr = context.DeadlineExceeded
	f.listErr = context.DeadlineExceeded
	f.mu.Unlock()
	r.click("Turn on notes", func() bool { return r.shows("Could not load MCP servers") })
	if !r.shows("Could not connect to notes") || !r.shows("Turn off notes") || r.shows("could not be changed") {
		t.Fatalf("lost the saved change or connection error: %q", r.tt.Texts())
	}
	f.mu.Lock()
	f.listErr = nil
	f.mu.Unlock()
	r.app.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("listing recovered", func() bool { return !r.shows("Could not load MCP servers") })
}

func (d *fakeDaemon) SessionMCPServers(context.Context, string) ([]contract.SessionMCPServer, error) {
	f := &d.mcp
	f.mu.Lock()
	f.reads++
	slow := f.slow
	f.mu.Unlock()
	if slow != nil {
		<-slow
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.session == nil {
		f.session = []contract.SessionMCPServer{}
		for _, server := range f.list.Servers {
			f.session = append(f.session, contract.SessionMCPServer{MCPServerInfo: server})
		}
	}
	return slices.Clone(f.session), f.listErr
}

func (d *fakeDaemon) SetSessionMCPServer(_ context.Context, session string, set contract.SetSessionMCPServer) ([]contract.SessionMCPServer, error) {
	f := &d.mcp
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" {
		return nil, &client.Error{Code: string(models.CodeInvalidArgument), Message: f.refuse}
	}
	word := " on"
	if set.Off {
		word = " off"
	}
	f.changes = append(f.changes, session+": "+set.Name+word)
	f.session = slices.Clone(f.session)
	for i := range f.session {
		if f.session[i].Name == set.Name {
			f.session[i].Off = set.Off
		}
	}
	return slices.Clone(f.session), nil
}

func TestMCPFollowsTheConnectedDaemon(t *testing.T) {
	r := newRig(t)
	a, fake := r.app, &r.daemon.mcp
	reads := func() int {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.listReads
	}
	a.room.overviewShown.Set(true)
	a.noticed(contract.Notice{Kind: contract.NoticeSessions})
	a.noticed(contract.Notice{Kind: contract.NoticeCatalog})
	r.until("catalog refreshed", func() bool { return !a.status.comes() && !a.mcp.list.comes() })
	if got := reads(); got != 1 {
		t.Errorf("asked for unchanged MCP list %d times, want once", got)
	}
	list := mcpSample()
	list.Servers = list.Servers[1:2]
	fake.mu.Lock()
	fake.list = list
	fake.mu.Unlock()
	a.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("disabled server loaded", func() bool { return len(a.mcp.list.Peek().Servers) == 1 })
	if mcpCard().speaks(a) {
		t.Error("all servers are disabled but the workspace card is visible")
	}
	a.panes.showPage(pageMCP)
	r.until("disabled server still in Settings", func() bool { return r.shows("notes") && !a.mcp.list.comes() })
	started := make(chan context.Context, 1)
	fake.mu.Lock()
	fake.reading = started
	fake.mu.Unlock()
	a.mcp.noticed()
	r.until("request in progress", func() bool { return len(started) == 1 })
	old := <-started
	before := reads()
	fake.mu.Lock()
	fake.unmounted = true
	fake.mu.Unlock()
	a.linked()
	if old.Err() == nil {
		t.Error("the request to the previous daemon is still live")
	}
	r.until("new daemon status", func() bool { return !a.status.comes() && !a.mcp.list.comes() })
	a.noticed(contract.Notice{Kind: contract.NoticeMCPServers})
	r.until("notice handled", func() bool { return !a.mcp.list.comes() })
	if r.shows(mcpTitle) || len(a.mcp.list.Peek().Servers) != 0 || reads() != before {
		t.Errorf("unmounted MCP: visible=%v servers=%d extra requests=%d", r.shows(mcpTitle), len(a.mcp.list.Peek().Servers), reads()-before)
	}
}

func TestDisablingTheLastServerClosesMCPInspection(t *testing.T) {
	r := mcpSessionRig(t)
	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.list = contract.MCPServerList{}
	r.daemon.mcp.mu.Unlock()
	r.app.mcp.noticed()
	r.until("MCP inspection closed", func() bool { return r.app.panes.shown() == paneBody })
}
