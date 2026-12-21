package local_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// folders makes n folders of a test, each with the rule file it names, and
// returns their paths.
func folders(t *testing.T, rules ...string) []string {
	t.Helper()
	var out []string
	for _, file := range rules {
		dir := t.TempDir()
		name, text, _ := strings.Cut(file, "=")
		write(t, filepath.Join(dir, name), text+"\n")
		out = append(out, dir)
	}
	return out
}

// workspaceOf makes a named Workspace of the folders, with rules of its own.
func workspaceOf(t *testing.T, s *served, name, rules string, dirs ...string) contract.WorkspaceInfo {
	t.Helper()
	ctx := context.Background()
	info, err := s.client.NewWorkspace(ctx, contract.NewWorkspace{Name: name, Folders: dirs})
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if rules != "" {
		change := contract.ChangeWorkspace{Rules: &contract.ChangeRules{Text: rules}}
		if info, err = s.client.ChangeWorkspace(ctx, info.ID, change); err != nil {
			t.Fatalf("ChangeWorkspace: %v", err)
		}
	}
	return info
}

// sessionIn is a new Session whose workspace is dir.
func sessionIn(t *testing.T, s *served, dir string) string {
	t.Helper()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: dir})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return session.ID
}

// One conversation in a Workspace of two folders. A command changes a file in
// each and both are reported; the request holds the rules of both folders; the
// Agent adds a third folder to workspace.json with the write tool, which the
// Run in flight does not see and the next Run does.
func TestAConversationInAWorkspaceOfTwoFolders(t *testing.T) {
	t.Parallel()
	dirs := folders(t, "AGENTS.md=Receipts rule: file by month.", "CLAUDE.md=Downloads rule: keep the names.", "AGENTS.md=Archive rule: never delete.")
	receipts, downloads, archive := dirs[0], dirs[1], dirs[2]
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolBash, contract.BashArgs{Command: "echo 1 > '" + receipts + "/new.txt'; echo 2 > '" + downloads + "/new.txt'"})),
		testkit.ToolCalls(call(t, "call-2", contract.ToolWrite, contract.WriteArgs{
			Path:    contract.WorkspaceFile,
			Content: `{"name": "Taxes", "folders": [` + jsonString(t, receipts) + `, ` + jsonString(t, downloads) + `, ` + jsonString(t, archive) + `]}`,
		})),
		testkit.Text("done"),
		testkit.Text("seen"),
	)
	cfg, _ := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	info := workspaceOf(t, s, "Taxes", "Workspace rule: be brief.", receipts, downloads)
	id := sessionIn(t, s, info.Dir)
	s.run(id, "tidy up", model, 3)
	s.run(id, "what now", model, 4)

	requests := model.Requests()
	first := allMessageText(requests[0])
	for _, want := range []string{
		"Answer in one line.", "Workspace rule: be brief.", "Receipts rule: file by month.", "Downloads rule: keep the names.",
		"Workspace: Taxes\nThe work is in these folders:\n- " + receipts + "\n- " + downloads + "\n", "Commands start in " + info.Dir,
	} {
		if !strings.Contains(first, want) {
			t.Errorf("the first request lacks %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "Archive rule") || strings.Contains(first, archive) {
		t.Errorf("the first request holds the folder that was not bound yet:\n%s", first)
	}
	assertChanged(t, s, id, filepath.Join(receipts, "new.txt"), filepath.Join(downloads, "new.txt"))

	if requests[2].SystemInstructions != requests[0].SystemInstructions || requests[3].SystemInstructions != requests[0].SystemInstructions {
		t.Errorf("SystemInstructions changed:\n0: %s\n2: %s\n3: %s", requests[0].SystemInstructions, requests[2].SystemInstructions, requests[3].SystemInstructions)
	}
	if strings.Contains(allMessageText(requests[2]), "Archive rule") {
		t.Errorf("the newly bound folder leaked into the in-flight Run:\n%s", allMessageText(requests[2]))
	}
	if got, want := asJSON(t, requests[3].Messages[:len(requests[2].Messages)]), asJSON(t, requests[2].Messages); got != want {
		t.Errorf("binding a folder mutated earlier messages instead of appending:\n%s\nwas\n%s", got, want)
	}
	nextTail := allMessageText(models.ModelRequest{Messages: requests[3].Messages[len(requests[2].Messages):]})
	for _, want := range []string{"Archive rule: never delete.", "- " + archive + "\n"} {
		if !strings.Contains(nextTail, want) {
			t.Errorf("the next Run's tail lacks %q:\n%s", want, nextTail)
		}
	}
	list, err := s.client.Workspaces(context.Background())
	if err != nil || len(list.Workspaces) != 1 || len(list.Workspaces[0].Folders) != 3 {
		t.Errorf("the Agent's change is not in the list: %+v, %v", list, err)
	}
}

// jsonString is s as a JSON string.
func jsonString(t *testing.T, s string) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// assertChanged checks that the tool results a Session committed name exactly
// the files, which its commands changed.
func assertChanged(t *testing.T, s *served, session string, want ...string) {
	t.Helper()
	events, err := s.local.Runner().Events(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range events {
		committed, ok := event.(core.ToolResultCommitted)
		if !ok || committed.Message.ToolResult == nil {
			continue
		}
		var files []contract.ChangedFile
		if raw := committed.Message.ToolResult.Metadata[contract.MetaChanged]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &files); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range files {
			got = append(got, f.Path)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the commands' results name %v, want %v", got, want)
	}
}

// A removed Workspace is a plain folder: its conversation goes on, with the
// rules of its directory and without its bound folders, and loses nothing.
func TestARemovedWorkspaceKeepsItsConversation(t *testing.T) {
	t.Parallel()
	dirs := folders(t, "AGENTS.md=Receipts rule: file by month.")
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
	cfg, _ := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	info := workspaceOf(t, s, "Taxes", "Workspace rule: be brief.", dirs[0])
	id := sessionIn(t, s, info.Dir)
	s.run(id, "first", model, 1)
	if err := s.client.RemoveWorkspace(context.Background(), info.ID); err != nil {
		t.Fatalf("RemoveWorkspace: %v", err)
	}
	s.run(id, "second", model, 2)

	requests := model.Requests()
	if requests[1].SystemInstructions != requests[0].SystemInstructions {
		t.Errorf("SystemInstructions changed after removing Workspace:\n%s\nwas\n%s", requests[1].SystemInstructions, requests[0].SystemInstructions)
	}
	before := allMessageText(requests[0])
	if !strings.Contains(before, "Receipts rule") || !strings.Contains(before, "Workspace: Taxes") {
		t.Fatalf("the first request lacks the Workspace:\n%s", before)
	}
	if got, want := asJSON(t, requests[1].Messages[:len(requests[0].Messages)]), asJSON(t, requests[0].Messages); got != want {
		t.Errorf("removing Workspace mutated earlier messages instead of appending:\n%s\nwas\n%s", got, want)
	}
	afterTail := allMessageText(models.ModelRequest{Messages: requests[1].Messages[len(requests[0].Messages):]})
	if want := "<workspace>\n" + info.Dir + "\n</workspace>"; !strings.Contains(afterTail, want) {
		t.Errorf("the second request's tail lacks %q:\n%s", want, afterTail)
	}
	if !strings.Contains(afterTail, "were removed during this conversation") || !strings.Contains(afterTail, dirs[0]) {
		t.Errorf("the second request's tail lacks the removed folder rule notice:\n%s", afterTail)
	}
	if len(requests[1].Messages) <= len(requests[0].Messages) || models.TextOf(requests[1].Messages[1]) != "first" {
		t.Errorf("the conversation did not go on from its history: %d messages after %d", len(requests[1].Messages), len(requests[0].Messages))
	}
	if list, err := s.client.Workspaces(context.Background()); err != nil || len(list.Workspaces) != 0 {
		t.Errorf("the removed Workspace is listed: %+v, %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(info.Dir, contract.WorkspaceRemovedFile)); err != nil {
		t.Errorf("the Workspace's file was not kept under its new name: %v", err)
	}
}

// A conversation in a plain folder beside the Workspaces is not touched by
// them: its instruction names no Workspace.
func TestAPlainFolderBesideWorkspacesCarriesNoWorkspace(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("one"))
	cfg, plain := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	workspaceOf(t, s, "Taxes", "Workspace rule: be brief.", folders(t, "AGENTS.md=Receipts rule")[0])
	s.run(sessionIn(t, s, plain), "first", model, 1)
	got := allMessageText(model.Requests()[0])
	if want := "<workspace>\n" + plain + "\n</workspace>"; !strings.Contains(got, want) || strings.Contains(got, "Workspace:") || strings.Contains(got, "Be brief") {
		t.Errorf("the workspace context of a plain folder:\n%s", got)
	}
}

// The routes: a Workspace is made, listed, renamed, given folders and rules,
// and removed, and each change is announced to the Clients.
func TestTheWorkspaceRoutes(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("unused"))
	cfg, _ := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	ctx := context.Background()
	notices, err := s.client.Notices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = notices.Close() }()
	announced := func(step string) {
		t.Helper()
		for {
			notice, err := notices.Next(ctx)
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
			if notice.Kind == contract.NoticeWorkspaces {
				return
			}
		}
	}

	info, err := s.client.NewWorkspace(ctx, contract.NewWorkspace{Name: "Taxes", Folders: []string{"~/Receipts", "relative"}})
	if !client.IsCode(err, "invalid_argument") {
		t.Fatalf("a relative folder: %v, want invalid_argument", err)
	}
	if info, err = s.client.NewWorkspace(ctx, contract.NewWorkspace{Name: "Taxes", Folders: []string{"/no/such/disk"}}); err != nil {
		t.Fatal(err)
	}
	announced("create")
	if info.ID != "Taxes" || !info.Folders[0].Missing || info.Dir != filepath.Join(cfg.GlobalDir, "workspaces", "Taxes") {
		t.Errorf("created = %+v", info)
	}
	name := "Receipts"
	info, err = s.client.ChangeWorkspace(ctx, info.ID, contract.ChangeWorkspace{Name: &name, Rules: &contract.ChangeRules{Text: "Be brief."}})
	if err != nil || info.Name != "Receipts" || info.ID != "Taxes" || info.Rules != "Be brief." {
		t.Fatalf("changed = %+v, %v", info, err)
	}
	announced("change")
	_, err = s.client.ChangeWorkspace(ctx, info.ID, contract.ChangeWorkspace{Rules: &contract.ChangeRules{From: "stale", Text: "x"}})
	if !client.IsCode(err, "conflict") {
		t.Errorf("a stale change of the rules: %v, want conflict", err)
	}
	if _, err = s.client.ChangeWorkspace(ctx, "nothing", contract.ChangeWorkspace{Name: &name}); !client.IsCode(err, "not_found") {
		t.Errorf("an unknown Workspace: %v, want not_found", err)
	}
	catalog, err := s.client.Catalog(ctx, info.Dir)
	if err != nil || !slices.ContainsFunc(catalog.Rules, func(r contract.RuleInfo) bool {
		return r.Layer == "workspace" && r.Path == filepath.Join(info.Dir, "AGENTS.md") && r.Bytes == len("Be brief.")
	}) {
		t.Errorf("the Catalog of its directory lacks its rules: %+v, %v", catalog.Rules, err)
	}
	list, err := s.client.Workspaces(ctx)
	if err != nil || len(list.Workspaces) != 1 || list.Workspaces[0].Name != "Receipts" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := s.client.RemoveWorkspace(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	announced("remove")
	if err := s.client.RemoveWorkspace(ctx, info.ID); !client.IsCode(err, "not_found") {
		t.Errorf("a second remove: %v, want not_found", err)
	}
}

// An ID names nothing outside the directory of Workspaces: a path that climbs
// out, a slash, an encoded slash, an absolute path and a link are all refused,
// and no file outside is changed.
func TestAWorkspaceIDReachesNothingOutsideTheirDirectory(t *testing.T) {
	t.Parallel()
	cfg, _ := desk(t, testkit.NewFakeModel(testkit.Text("unused")))
	s := start(t, cfg)
	defer s.close()
	outside := filepath.Join(cfg.GlobalDir, contract.WorkspaceFile)
	const original = `{"name": "Outside", "folders": []}`
	write(t, outside, original)
	other := t.TempDir()
	write(t, filepath.Join(other, contract.WorkspaceFile), original)
	if err := os.MkdirAll(filepath.Join(cfg.GlobalDir, "workspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(cfg.GlobalDir, "workspaces", "link")); err != nil {
		t.Skipf("no links here: %v", err)
	}

	paths := []string{"..", "%2e%2e", "..%2F", "..%2Fx", "a%2Fb", "%2Fetc", "%2Fetc%2Fpasswd", "..%5Cx", "link", "link%2F..", ".", "%2e"}
	httpc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, id := range paths {
		for _, method := range []string{http.MethodPost, http.MethodDelete} {
			req, err := http.NewRequest(method, s.server.URL+"/daemon/v1/workspaces/"+id, strings.NewReader(`{"name": "Taken over"}`))
			if err != nil {
				t.Fatal(err)
			}
			resp, err := httpc.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode/100 == 2 {
				t.Errorf("%s %s answered %d", method, id, resp.StatusCode)
			}
		}
	}
	ctx := context.Background()
	name := "Taken over"
	for _, id := range []string{"..", "../x", "a/b", "/etc", "link", "link/..", ""} {
		if _, err := s.client.ChangeWorkspace(ctx, id, contract.ChangeWorkspace{Name: &name}); err == nil {
			t.Errorf("ChangeWorkspace(%q) was accepted", id)
		}
		if err := s.client.RemoveWorkspace(ctx, id); err == nil {
			t.Errorf("RemoveWorkspace(%q) was accepted", id)
		}
	}
	for _, path := range []string{outside, filepath.Join(other, contract.WorkspaceFile)} {
		if got, err := os.ReadFile(path); err != nil || string(got) != original {
			t.Errorf("%s = %q, %v: a route changed a file outside the Workspaces", path, got, err)
		}
	}
}

// A Daemon with no configuration directory has no Workspaces: the list is
// empty and a make is refused in plain words.
func TestNoConfigurationDirectoryMeansNoNamedWorkspaces(t *testing.T) {
	t.Parallel()
	cfg, _ := desk(t, testkit.NewFakeModel(testkit.Text("unused")))
	cfg.GlobalDir = ""
	s := start(t, cfg)
	defer s.close()
	ctx := context.Background()
	list, err := s.client.Workspaces(ctx)
	if err != nil || list.Workspaces == nil || len(list.Workspaces) != 0 {
		t.Errorf("list = %+v, %v, want an empty list", list, err)
	}
	_, err = s.client.NewWorkspace(ctx, contract.NewWorkspace{Name: "Taxes"})
	if !client.IsCode(err, "invalid_argument") || !strings.Contains(err.Error(), "no configuration directory") {
		t.Errorf("NewWorkspace: %v, want a refusal that says there is no configuration directory", err)
	}
}
