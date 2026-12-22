package local_test

import (
	"os"
	"path/filepath"
	"slices"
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
