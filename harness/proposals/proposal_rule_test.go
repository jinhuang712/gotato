package proposals

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/rules"
)

// A rule the model proposes for every file is a rule for the whole
// conversation, so it is always on and does not wait for a file to be touched.
// The person's own globs stay as they wrote them.
func TestAProposalForEveryFileIsAlwaysOn(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir(), t.TempDir(), rules.NewStore())
	for slug, c := range map[string]struct{ paths, want []string }{
		"every-file":    {paths: []string{"**/*"}},
		"every-file-2":  {paths: []string{"**"}},
		"some-and-all":  {paths: []string{"**/*.go", "*"}},
		"some-files":    {paths: []string{"**/*.go"}, want: []string{"**/*.go"}},
		"a-folder-only": {paths: []string{"docs/**"}, want: []string{"docs/**"}},
	} {
		p, _, err := s.Enqueue(EnqueueRequest{SessionID: "s1", Args: contract.RememberArgs{
			Action: contract.ProposalActionCreate, ID: slug, Scope: contract.RuleScopeGlobal, Body: "Rule " + slug + ".", Paths: c.paths,
		}})
		if err != nil || !slices.Equal(p.Paths, c.want) {
			t.Errorf("%s: paths %q, err %v; want %q", slug, p.Paths, err, c.want)
		}
		if slug != "every-file" {
			continue
		}
		own := []string{"**/*"}
		if got, err := s.Approve(p.ID, contract.ApproveProposal{Paths: &own}); err != nil || !slices.Equal(got.Rule.Paths, own) {
			t.Errorf("the person's paths became %q, err %v; want %q", got.Rule.Paths, err, own)
		}
	}
}

// A second proposal for the same rule takes the place of the first, which
// could no longer be approved once the other was. The first stays readable as
// dismissed, and a proposal for another rule or another workspace is left alone.
func TestANewerProposalForARuleReplacesTheOlder(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir(), t.TempDir(), rules.NewStore())
	propose := func(ws, scope, slug, body string) contract.RuleProposal {
		t.Helper()
		p, dedup, err := s.Enqueue(EnqueueRequest{SessionID: "s1", Workspace: ws, Args: contract.RememberArgs{
			Action: contract.ProposalActionCreate, ID: slug, Scope: scope, Body: body,
		}})
		if err != nil || dedup {
			t.Fatalf("Enqueue %s: dedup=%v err=%v", slug, dedup, err)
		}
		return p
	}
	wsA, wsB := t.TempDir(), t.TempDir()
	old := propose(wsA, contract.RuleScopeWorkspace, "owner", "First wording.")
	other := propose(wsA, contract.RuleScopeWorkspace, "tests", "Another rule.")
	elsewhere := propose(wsB, contract.RuleScopeWorkspace, "owner", "Another workspace.")
	oldGlobal := propose(wsA, contract.RuleScopeGlobal, "owner", "Global, first wording.")
	newer := propose(wsA, contract.RuleScopeWorkspace, "owner", "Second wording.")
	newerGlobal := propose(wsB, contract.RuleScopeGlobal, "owner", "Global, second wording.")

	for _, c := range []struct {
		p    contract.RuleProposal
		want string
	}{
		{old, contract.ProposalStatusDismissed},
		{oldGlobal, contract.ProposalStatusDismissed},
		{other, contract.ProposalStatusPending},
		{elsewhere, contract.ProposalStatusPending},
		{newer, contract.ProposalStatusPending},
		{newerGlobal, contract.ProposalStatusPending},
	} {
		if got, err := s.Get(c.p.ID); err != nil || got.Status != c.want {
			t.Errorf("%q is %s, err %v; want %s", c.p.Body, got.Status, err, c.want)
		}
	}
	if got, err := s.Approve(newer.ID, contract.ApproveProposal{}); err != nil || got.Rule.Body != "Second wording." {
		t.Errorf("Approve = %+v, %v", got, err)
	}
}

// An approved update of a rule leaves the comments, the order of the fields and
// the line endings of its file as the person wrote them.
func TestAnApprovedUpdateKeepsWhatThePersonWrote(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "rules", "style.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const front = "\uFEFF---\r\n# keep this\r\nenabled: true # on since May\r\npriority: high\r\n---\r\n"
	if err := os.WriteFile(path, []byte(front+"old\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(t.TempDir(), dir, rules.NewStore())
	p, _, err := s.Enqueue(EnqueueRequest{SessionID: "s1", Args: contract.RememberArgs{
		Action: contract.ProposalActionUpdate, ID: "style", Scope: contract.RuleScopeGlobal, Body: "new",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Approve(p.ID, contract.ApproveProposal{}); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != front+"new\r\n" {
		t.Errorf("the file holds %q, %v", raw, err)
	}
}

// In a named Workspace a proposal changes the rule where it is: in the
// Workspace, or else in the one folder it binds that has the rule.
func TestAProposalChangesTheRuleOfABoundFolder(t *testing.T) {
	t.Parallel()
	space, one, two := t.TempDir(), t.TempDir(), t.TempDir()
	store := rules.NewStore()
	for dir, slugs := range map[string][]string{space: {"both"}, one: {"both", "style", "twice"}, two: {"twice"}} {
		for _, slug := range slugs {
			if _, err := store.Save(rules.SaveRequest{Layer: rules.LayerWorkspace, RootDir: dir, Slug: slug, Rule: rules.Rule{Body: "old", Enabled: true}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := New(t.TempDir(), t.TempDir(), store)
	propose := func(action, slug string) (contract.RuleProposal, error) {
		p, _, err := s.Enqueue(EnqueueRequest{SessionID: "s1", Workspace: space, Folders: []string{one, two}, Args: contract.RememberArgs{
			Action: action, ID: slug, Scope: contract.RuleScopeWorkspace, Body: "new",
		}})
		return p, err
	}
	for _, c := range []struct{ action, slug, want string }{
		{contract.ProposalActionUpdate, "style", one},
		{contract.ProposalActionDisable, "style", one},
		{contract.ProposalActionUpdate, "both", space},
		{contract.ProposalActionCreate, "fresh", space},
	} {
		p, err := propose(c.action, c.slug)
		if err != nil || p.Workspace != c.want {
			t.Errorf("%s %s is for %q, %v; want %q", c.action, c.slug, p.Workspace, err, c.want)
			continue
		}
		if _, err := s.Approve(p.ID, contract.ApproveProposal{}); err != nil {
			t.Errorf("approve %s %s: %v", c.action, c.slug, err)
		}
	}
	if r, _, err := store.Get(rules.LayerWorkspace, one, "style"); err != nil || r.Body != "new" || r.Enabled {
		t.Errorf("the rule of the folder is %+v, %v; want the new body, turned off", r, err)
	}
	if _, _, err := store.Get(rules.LayerWorkspace, space, "style"); !errors.Is(err, rules.ErrNotFound) {
		t.Errorf("the Workspace has a second style: %v", err)
	}
	if _, err := propose(contract.ProposalActionCreate, "style"); !errors.Is(err, ErrConflict) {
		t.Errorf("a second style beside that of the folder: %v, want ErrConflict", err)
	}
	if _, err := propose(contract.ProposalActionUpdate, "twice"); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), one) || !strings.Contains(err.Error(), two) {
		t.Errorf("a rule of two folders: %v, want ErrConflict with both", err)
	}
}
