package local_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// refusedWith fails the test unless err is the Daemon's refusal of something
// that did not run, whose text holds each of words.
func refusedWith(t *testing.T, err error, words ...string) {
	t.Helper()
	refused, ok := errors.AsType[*client.Error](err)
	if !ok || refused.Status >= http.StatusInternalServerError || !refused.NotRun {
		t.Fatalf("err = %v, want a refusal of a Run that did not start", err)
	}
	for _, word := range words {
		if !strings.Contains(refused.Message, word) {
			t.Errorf("refusal = %q, want %q in it", refused.Message, word)
		}
	}
}

// A Run that starts while the person edits workspace.json is told nothing: the
// Workspace still binds what the file said last.
func TestARunInTheMiddleOfAnEditKeepsTheWorkspace(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"))
	cfg, bound := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	info, err := s.client.NewWorkspace(t.Context(), contract.NewWorkspace{Name: "Taxes", Folders: []string{bound}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: info.Dir})
	if err != nil {
		t.Fatal(err)
	}
	s.run(session.ID, "first", model, 1)
	file := filepath.Join(info.Dir, contract.WorkspaceFile)
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, string(text)+",")
	s.run(session.ID, "second", model, 2)
	before, after := model.Requests()[0], model.Requests()[1]
	if len(after.Messages) != len(before.Messages)+2 || hasAnyText(after, "No folder is bound") {
		t.Errorf("the edit was told to the model: %s", asJSON(t, after.Messages))
	}
}

// A Workspace whose file was never read well is not one that binds no folder: a
// Run in it is refused with the file's problem, which the list of the
// Workspaces has too.
func TestARunInAWorkspaceThatIsNotKnownIsRefused(t *testing.T) {
	t.Parallel()
	cfg, _ := desk(t, testkit.NewFakeModel())
	dir := filepath.Join(cfg.GlobalDir, contract.WorkspacesDir, "taxes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, contract.WorkspaceFile), `{"name": "Taxes",`)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: dir})
	if err != nil {
		t.Fatal(err)
	}
	refusedWith(t, s.client.Prompt(t.Context(), session.ID, contract.Prompt{Text: "hi"}), contract.WorkspaceFile, "does not parse")
	list, err := s.client.Workspaces(t.Context())
	if err != nil || len(list.Workspaces) != 1 || len(list.Workspaces[0].Problems) != 1 {
		t.Errorf("the list = %+v, %v, want the Workspace with its problem", list, err)
	}
	problemOfCatalog(t, s, dir, filepath.Join(list.Workspaces[0].Dir, contract.WorkspaceFile), "does not parse")
}

// A message to a conversation whose folder is gone says so and what helps.
func TestAPromptInAFolderThatIsGoneSaysSo(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("done"))
	cfg, dir := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	refusedWith(t, s.client.Prompt(t.Context(), session.ID, contract.Prompt{Text: "hi"}), "the folder "+session.Workspace+" is not there", "choose another one")
	problemOfCatalog(t, s, session.Workspace, session.Workspace, "is not there; choose another one for this conversation")
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	refusedWith(t, s.client.Prompt(t.Context(), session.ID, contract.Prompt{Text: "hi"}), "the folder "+session.Workspace+" is a file now", "choose another one")
	if _, err := s.client.SetSessionWorkspace(t.Context(), session.ID, contract.SetSessionWorkspace{Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	s.run(session.ID, "hi again", model, 1)
}

// problemOfCatalog checks that the Catalog of a workspace has one problem, of path,
// whose reason begins with why.
func problemOfCatalog(t *testing.T, s *served, workspace, path, why string) {
	t.Helper()
	catalog, err := s.client.Catalog(t.Context(), workspace)
	if err != nil || len(catalog.Problems) != 1 || catalog.Problems[0].Path != path || !strings.HasPrefix(catalog.Problems[0].Why, why) {
		t.Errorf("the Catalog of %s has the problems %+v, %v, want one of %s that says %q", workspace, catalog.Problems, err, path, why)
	}
}
