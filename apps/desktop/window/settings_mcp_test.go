package window

import (
	"context"
	"fmt"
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
	mu      sync.Mutex
	list    contract.MCPServerList
	changes []string
	checked []string
	// refuse is the reason the fake refuses every change with, when set.
	refuse string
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

func (d *fakeDaemon) MCPServers(context.Context) (contract.MCPServerList, error) {
	f := &d.mcp
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.list
	out.Servers = slices.Clone(f.list.Servers)
	return out, nil
}

func (d *fakeDaemon) ChangeMCPServer(_ context.Context, name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error) {
	f := &d.mcp
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" {
		return contract.MCPServerInfo{}, &client.Error{Code: string(models.CodeInvalidArgument), Message: "harness: " + f.refuse}
	}
	at := f.at(name)
	if at < 0 {
		return contract.MCPServerInfo{}, nil
	}
	s := &f.list.Servers[at]
	for i := range s.Tools {
		if on, named := c.Tools[s.Tools[i].Name]; named {
			s.Tools[i].Disabled = !on
			f.changes = append(f.changes, fmt.Sprintf("%s.%s %v", name, s.Tools[i].Name, on))
		}
	}
	s.Tokens = fakeListed(s.Tools)
	if c.Disabled == nil {
		return *s, nil
	}
	s.Disabled, s.State = *c.Disabled, contract.MCPStateIdle
	word := " on"
	if s.Disabled {
		s.State, word = contract.MCPStateOff, " off"
	}
	f.changes = append(f.changes, name+word)
	return *s, nil
}

func (d *fakeDaemon) CheckMCPServer(_ context.Context, name string) (contract.MCPServerInfo, error) {
	f := &d.mcp
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checked = append(f.checked, name)
	at := f.at(name)
	if at < 0 {
		return contract.MCPServerInfo{}, nil
	}
	s := &f.list.Servers[at]
	s.State, s.Error = contract.MCPStateConnected, ""
	s.Tools = []contract.MCPTool{{Name: "ping", Description: "Answers pong.", Tokens: 40}}
	s.Tokens = fakeListed(s.Tools)
	return *s, nil
}

// fakeListed is what the fake says a server takes of every conversation: 10
// tokens for each tool that is on.
func fakeListed(tools []contract.MCPTool) int {
	const each = 10
	on := 0
	for _, t := range tools {
		if !t.Disabled {
			on++
		}
	}
	return on * each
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
			State: contract.MCPStateFailed, Error: "mcp tracker: the server answered 401"},
	}}
}

// mcpRig opens the MCP servers page of a window on a fake Daemon that keeps
// the servers of list.
func mcpRig(t *testing.T, list contract.MCPServerList) *rig {
	t.Helper()
	r := newRig(t)
	r.daemon.mcp.list = list
	r.app.cfg.OpenPath = func(string) {}
	r.app.settingsShown.Set(true)
	r.app.settingsPage.Set(pageMCP)
	want := mcpAsk
	if len(list.Servers) > 0 {
		want = list.Servers[len(list.Servers)-1].Name
	}
	r.until("the MCP servers page shows", func() bool { return r.shows(want) })
	return r
}

// The page says of each server what the Daemon says: how many of its tools
// are on and what it takes of the context, or why it failed, and nothing of
// one that is off, which its switch says; and first what the servers take in
// all. A click unfolds a server's tools,
// each with what it does and what it adds, then what the server runs and the
// names its entry sets, and a second click folds them.
func TestTheMCPPageSaysHowEachServerStands(t *testing.T) {
	r := mcpRig(t, mcpSample())
	for _, want := range []string{"github", "2 of 3 tools", "20 + 680", "notes", "tracker", "The server answered 401", "Open mcp.json", mcpAsk,
		"20 tokens in every conversation, and up to 680 more as the agent loads tools."} {
		if !r.tt.HasExactText(want) {
			t.Errorf("the page does not say %q: %q", want, r.tt.Texts())
		}
	}
	if r.tt.HasExactText("Off") {
		t.Errorf("a server that is off says so beside its switch: %q", r.tt.Texts())
	}
	if r.shows("create_issue") {
		t.Fatalf("a server shows its tools before it is unfolded: %q", r.tt.Texts())
	}
	if err := r.tt.Click("github"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	for _, want := range []string{"npx -y github-mcp", "Sets GITHUB_TOKEN", "create_issue", "Opens an issue in a repository.", "+412", "search_code", "Searches the code of a repository.", "+268",
		"delete_repository", "Deletes a repository for good.", "+150"} {
		if !r.tt.HasExactText(want) {
			t.Errorf("the unfolded server does not say %q: %q", want, r.tt.Texts())
		}
	}
	if err := r.tt.Click("github"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if r.shows("create_issue") {
		t.Errorf("a second click left the tools unfolded: %q", r.tt.Texts())
	}
	if err := r.tt.Click("tracker"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.tt.HasExactText("https://tracker.example/mcp") || !r.tt.HasExactText("Sets Authorization") {
		t.Errorf("a failed server unfolded does not say what it runs: %q", r.tt.Texts())
	}
}

// What is wrong in the file is said on the page, and the servers that are
// right still show.
func TestTheMCPPageSaysWhatIsWrongInTheFile(t *testing.T) {
	list := mcpSample()
	list.Problems = []string{`mcp.json: "old" has neither a command nor a url`}
	r := mcpRig(t, list)
	if !r.tt.HasExactText(list.Problems[0]) || !r.tt.HasExactText("github") {
		t.Errorf("the page shows %q", r.tt.Texts())
	}
}

// The page changes a server by its switch alone. Turned off, the server is
// off on the Daemon; turned on, it is connected at once, so its line says
// how many tools it has. A change the Daemon refuses is said and not shown as
// made.
func TestTheMCPSwitchTurnsAServerOffAndOn(t *testing.T) {
	r := mcpRig(t, mcpSample())
	if err := r.tt.Click("github on"); err != nil {
		t.Fatal(err)
	}
	r.until("github is off", func() bool {
		changes, _ := r.daemon.mcp.sent()
		return len(changes) == 1 && !r.shows("of 3 tools")
	})
	if err := r.tt.Click("notes on"); err != nil {
		t.Fatal(err)
	}
	r.until("notes is on and connected", func() bool { return r.tt.HasExactText("1 tool") && r.tt.HasExactText("10 + 40") })
	if changes, checked := r.daemon.mcp.sent(); !slices.Equal(changes, []string{"github off", "notes on"}) || !slices.Equal(checked, []string{"notes"}) {
		t.Fatalf("the Daemon was sent the changes %q and the checks %q", changes, checked)
	}

	r.daemon.mcp.mu.Lock()
	r.daemon.mcp.refuse = "the file does not parse"
	r.daemon.mcp.mu.Unlock()
	if err := r.tt.Click("tracker on"); err != nil {
		t.Fatal(err)
	}
	r.until("the refusal shows", func() bool { return r.shows("The server could not be changed: the file does not parse") })
	if serverIn(r.app.mcp.list.Peek(), "tracker").Disabled {
		t.Errorf("a refused change is shown as made")
	}
	if changes, _ := r.daemon.mcp.sent(); len(changes) != 2 {
		t.Errorf("the Daemon took the refused change: %q", changes)
	}
}

// A tool of a server has a check of its own: turned off, the Daemon is told
// so, and the server's line counts neither it nor what it adds; turned on, it
// counts again.
func TestTheMCPPageTurnsAToolOffAndOn(t *testing.T) {
	r := mcpRig(t, mcpSample())
	if err := r.tt.Click("github"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if err := r.tt.Click("search_code on"); err != nil {
		t.Fatal(err)
	}
	r.until("search_code is off", func() bool { return r.tt.HasExactText("1 of 3 tools") && r.tt.HasExactText("10 + 412") })
	if err := r.tt.Click("delete_repository on"); err != nil {
		t.Fatal(err)
	}
	r.until("delete_repository is on", func() bool { return r.tt.HasExactText("2 of 3 tools") && r.tt.HasExactText("20 + 562") })
	if changes, checked := r.daemon.mcp.sent(); !slices.Equal(changes, []string{"github.search_code false", "github.delete_repository true"}) || len(checked) != 0 {
		t.Errorf("the Daemon was sent the changes %q and the checks %q", changes, checked)
	}
}

// Any other change is the Agent's: the last row opens a new conversation
// whose composer asks for it and names the file the servers are listed in,
// also on a page with no server.
func TestTheMCPPageAsksTheAgentForAnyOtherChange(t *testing.T) {
	for _, list := range []contract.MCPServerList{mcpSample(), {}} {
		r := mcpRig(t, list)
		if len(list.Servers) == 0 && r.shows("Open mcp.json") {
			t.Errorf("the page offers to open a file that may not be there: %q", r.tt.Texts())
		}
		if err := r.tt.Click(mcpAsk); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		draft := r.app.draft.Peek()
		if r.app.settingsShown.Peek() || !strings.Contains(draft, "MCP server") || !strings.Contains(draft, "/.config/gotato/mcp.json") {
			t.Errorf("asking the Agent left Settings shown %v with the draft %q", r.app.settingsShown.Peek(), draft)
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

// The page with servers in each state, one of them unfolded, a failed one
// unfolded, and with no server.
func TestSnapshotMCPServers(t *testing.T) {
	var none []string
	page := func() *App {
		a := settingsApp(pageMCP, &none, &none)
		a.mcp.list.Set(mcpPictured())
		return a
	}
	snap(t, "settings-mcp-listed", snapWidth, snapHeight, page().View)
	open := page()
	open.mcp.open.Set("github")
	snap(t, "settings-mcp-open", snapWidth, snapHeight, open.View)
	failed := page()
	failed.mcp.open.Set("tracker")
	snap(t, "settings-mcp-failed", snapWidth, snapHeight, failed.View)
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
			State: contract.MCPStateFailed, Error: "mcp tracker: the server answered 401"},
	}}
}
