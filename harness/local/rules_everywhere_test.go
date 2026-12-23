package local_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// The rules of everywhere are the global ones, those of each named Workspace
// and of the folders it binds, and those of each folder a conversation works
// in, each once and with the folder it belongs to, by which one is turned off.
func TestRulesOfEverywhere(t *testing.T) {
	t.Parallel()
	cfg, plain := desk(t, testkit.NewFakeModel())
	s := start(t, cfg)
	defer s.close()
	bound, unseen := t.TempDir(), t.TempDir()
	taxes, err := s.client.NewWorkspace(t.Context(), contract.NewWorkspace{Name: "Taxes", Folders: []string{bound}})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{plain, plain, bound, ""} {
		if _, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: dir}); err != nil {
			t.Fatal(err)
		}
	}
	rule := func(dir, slug string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, slug+".md"), "Follow "+slug+".\n")
	}
	rule(filepath.Join(cfg.GlobalDir, "rules"), "global")
	for slug, dir := range map[string]string{"space": taxes.Dir, "bound": bound, "plain": plain, "unseen": unseen} {
		rule(filepath.Join(dir, ".gotato", "rules"), slug)
	}

	list, err := s.client.RulesEverywhere(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range list.Rules {
		got = append(got, r.Layer+" "+r.Slug+" "+r.Source)
	}
	want := []string{"global global " + cfg.GlobalDir, "workspace space " + taxes.Dir, "workspace bound " + bound, "workspace plain " + plain}
	if !slices.Equal(got, want) || len(list.Problems) > 0 {
		t.Fatalf("the rules of everywhere are %q with problems %q, want %q", got, list.Problems, want)
	}

	off, in := false, list.Rules[2]
	if _, err := s.client.SetRuleEnabled(t.Context(), in.Slug, contract.SetRuleEnabled{Scope: in.Layer, Workspace: in.Source, Enabled: &off, ExpectedRevision: &in.Revision}); err != nil {
		t.Fatal(err)
	}
	if list, err = s.client.RulesEverywhere(t.Context()); err != nil || list.Rules[2].Enabled {
		t.Fatalf("the rule turned off is %+v, %v", list.Rules[2], err)
	}
}

// A rule file that cannot be read as a rule is a problem of the list, which
// names the file, and hides none of the others.
func TestRulesOfEverywhereSayWhichFileIsBroken(t *testing.T) {
	t.Parallel()
	cfg, folder := desk(t, testkit.NewFakeModel())
	s := start(t, cfg)
	defer s.close()
	if _, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: folder}); err != nil {
		t.Fatal(err)
	}
	var broken []string
	for dir, text := range map[string]string{
		filepath.Join(cfg.GlobalDir, "rules"):     "---\nenabled: perhaps\n---\nText.\n",
		filepath.Join(folder, ".gotato", "rules"): "\n---\nenabled: false\nText.\n",
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "good.md"), "Follow this.\n")
		write(t, filepath.Join(dir, "broken.md"), text)
		broken = append(broken, filepath.Join(dir, "broken.md"))
	}
	response, err := http.Get(s.server.URL + contract.RouteRules + "?everywhere=true")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var list contract.AtomicRuleList
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("GET = %d, %v, want 200 and a list", response.StatusCode, err)
	}
	if len(list.Rules) != 2 || list.Rules[0].Slug != "good" || list.Rules[1].Slug != "good" {
		t.Errorf("the rules are %+v, want the good one of each folder", list.Rules)
	}
	if len(list.Problems) != 2 {
		t.Fatalf("the problems are %q, want one of each broken file", list.Problems)
	}
	for _, path := range broken {
		if !slices.ContainsFunc(list.Problems, func(p string) bool { return strings.HasPrefix(p, path+": ") }) {
			t.Errorf("the problems %q do not name %s", list.Problems, path)
		}
	}
}

// Workspaces that cannot be read are a problem of the list, since the rules of
// every one of them are missing from it.
func TestRulesOfEverywhereSayThatTheWorkspacesCannotBeRead(t *testing.T) {
	t.Parallel()
	cfg, _ := desk(t, testkit.NewFakeModel())
	s := start(t, cfg)
	defer s.close()
	write(t, filepath.Join(cfg.GlobalDir, contract.WorkspacesDir), "a file where the directory should be")
	list, err := s.client.RulesEverywhere(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Problems) != 1 || !strings.Contains(list.Problems[0], contract.WorkspacesDir) {
		t.Errorf("the problems are %q, want one that names the Workspaces", list.Problems)
	}
}
