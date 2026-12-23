package proposals

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/rules"
)

func TestStoreEnqueueDedupApproveAndConflictDetection(t *testing.T) {
	t.Parallel()
	dataDir, globalDir, wsDir := t.TempDir(), t.TempDir(), t.TempDir()
	ruleStore := rules.NewStore()
	s := New(dataDir, globalDir, ruleStore)

	// Unbound session cannot propose a workspace-scoped rule.
	_, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1",
		Args: contract.RememberArgs{
			Action: contract.ProposalActionCreate,
			ID:     "ws-only",
			Scope:  contract.RuleScopeWorkspace,
			Body:   "Workspace rule.",
		},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("unbound workspace proposal err = %v, want ErrInvalid", err)
	}

	// Enqueue create + deduplicate identical pending proposal.
	req := EnqueueRequest{
		SessionID: "s1",
		Workspace: wsDir,
		Args: contract.RememberArgs{
			Action:      contract.ProposalActionCreate,
			ID:          "no-emoji",
			Scope:       contract.RuleScopeGlobal,
			Description: "Avoid emoji",
			Priority:    "high",
			Body:        "Never use emoji.",
			Reason:      "User requested plain text.",
		},
	}
	p1, dedup, err := s.Enqueue(req)
	if err != nil || dedup || p1.Status != contract.ProposalStatusPending {
		t.Fatalf("Enqueue 1: p=%+v dedup=%v err=%v", p1, dedup, err)
	}
	p2, dedup, err := s.Enqueue(req)
	if err != nil || !dedup || p2.ID != p1.ID {
		t.Fatalf("Enqueue dup: p=%+v dedup=%v err=%v", p2, dedup, err)
	}

	// Reload from fresh Store sees persisted proposal.
	reloaded := New(dataDir, globalDir, ruleStore)
	list, err := reloaded.List(contract.ProposalStatusPending)
	if err != nil || len(list.Proposals) != 1 || list.Proposals[0].ID != p1.ID {
		t.Fatalf("reloaded List = %+v, err=%v", list, err)
	}

	// Approve with override writes atomic rule file.
	editedBody := "Never use emoji in replies."
	approved, err := reloaded.Approve(p1.ID, contract.ApproveProposal{Body: &editedBody})
	if err != nil || approved.Proposal.Status != contract.ProposalStatusApproved || approved.Rule.Body != editedBody {
		t.Fatalf("Approve = %+v, err=%v", approved, err)
	}
	if _, err := reloaded.Approve(p1.ID, contract.ApproveProposal{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second Approve err = %v, want ErrConflict", err)
	}

	// Queue an update, modify disk concurrently -> Approve must return ErrConflict (409).
	upd, _, err := reloaded.Enqueue(EnqueueRequest{
		SessionID: "s1",
		Args: contract.RememberArgs{
			Action: contract.ProposalActionUpdate,
			ID:     "no-emoji",
			Scope:  contract.RuleScopeGlobal,
			Body:   "Proposal update body.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue update: %v", err)
	}
	if upd.Was != editedBody || upd.Body != "Proposal update body." {
		t.Fatalf("an update says %q was %q, want the text of the file, %q", upd.Body, upd.Was, editedBody)
	}
	if _, err := ruleStore.Save(rules.SaveRequest{
		Layer:   rules.LayerGlobal,
		RootDir: globalDir,
		Slug:    "no-emoji",
		Rule:    rules.Rule{Required: true, Priority: rules.PriorityHigh, Enabled: true, Body: "Manual disk edit."},
	}); err != nil {
		t.Fatalf("manual Save: %v", err)
	}
	if _, err := reloaded.Approve(upd.ID, contract.ApproveProposal{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("Approve on stale revision err = %v, want ErrConflict", err)
	}

	// Dismiss settles the stale proposal cleanly.
	dismissed, err := reloaded.Dismiss(upd.ID)
	if err != nil || dismissed.Status != contract.ProposalStatusDismissed {
		t.Fatalf("Dismiss = %+v, err=%v", dismissed, err)
	}
}

func TestApproveIsCrashIdempotentAndSupportsDisable(t *testing.T) {
	t.Parallel()
	dataDir, globalDir := t.TempDir(), t.TempDir()
	ruleStore := rules.NewStore()
	s := New(dataDir, globalDir, ruleStore)

	p, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1",
		Args: contract.RememberArgs{
			Action: contract.ProposalActionCreate,
			ID:     "ask-push",
			Scope:  contract.RuleScopeGlobal,
			Body:   "Always ask before git push.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue create: %v", err)
	}
	// Simulate crash after rule file rename but before proposal queue save.
	if _, err := ruleStore.Save(rules.SaveRequest{
		Layer:   rules.LayerGlobal,
		RootDir: globalDir,
		Slug:    "ask-push",
		Rule:    rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Always ask before git push."},
	}); err != nil {
		t.Fatalf("pre-write target rule: %v", err)
	}
	approved, err := s.Approve(p.ID, contract.ApproveProposal{})
	if err != nil || approved.Proposal.Status != contract.ProposalStatusApproved {
		t.Fatalf("crash-idempotent Approve = %+v, err=%v", approved, err)
	}

	// Disable proposal toggles enabled=false cleanly.
	dis, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1",
		Args: contract.RememberArgs{
			Action: contract.ProposalActionDisable,
			ID:     "ask-push",
			Scope:  contract.RuleScopeGlobal,
			Reason: "No longer needed.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue disable: %v", err)
	}
	res, err := s.Approve(dis.ID, contract.ApproveProposal{})
	if err != nil || res.Rule.Enabled {
		t.Fatalf("Approve disable = %+v, err=%v", res, err)
	}
}

func TestProposalOverridesAndRevisionProtection(t *testing.T) {
	t.Parallel()
	dataDir, globalDir, wsDir := t.TempDir(), t.TempDir(), t.TempDir()
	ruleStore := rules.NewStore()
	s := New(dataDir, globalDir, ruleStore)

	// M3: Global create proposal from a bound Session preserves Workspace so
	// approving with --scope workspace writes to the originating workspace.
	pGlobal, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1", Workspace: wsDir,
		Args: contract.RememberArgs{
			Action: contract.ProposalActionCreate, ID: "local-pref",
			Scope: contract.RuleScopeGlobal, Body: "Use local test helper.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue global from bound session: %v", err)
	}
	retargeted, err := s.Approve(pGlobal.ID, contract.ApproveProposal{Scope: contract.RuleScopeWorkspace})
	if err != nil || retargeted.Rule.Layer != string(rules.LayerWorkspace) || retargeted.Rule.Source != wsDir {
		t.Fatalf("retarget create to workspace = %+v, err=%v", retargeted, err)
	}

	// M4: Updating a disabled rule preserves Enabled=false.
	if _, err := ruleStore.SetEnabled(rules.LayerWorkspace, wsDir, "local-pref", false, nil); err != nil {
		t.Fatalf("disable rule: %v", err)
	}
	updDisabled, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1", Workspace: wsDir,
		Args: contract.RememberArgs{
			Action: contract.ProposalActionUpdate, ID: "local-pref",
			Scope: contract.RuleScopeWorkspace, Body: "Updated while disabled.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue update disabled: %v", err)
	}
	// H5: Retargeting an update proposal must fail with ErrInvalid, never clobbering another slug/scope.
	if _, err := s.Approve(updDisabled.ID, contract.ApproveProposal{Slug: "other-slug"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("retarget update slug err = %v, want ErrInvalid", err)
	}
	if _, err := s.Approve(updDisabled.ID, contract.ApproveProposal{Scope: contract.RuleScopeGlobal}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("retarget update scope err = %v, want ErrInvalid", err)
	}
	approvedUpd, err := s.Approve(updDisabled.ID, contract.ApproveProposal{})
	if err != nil || approvedUpd.Rule.Enabled {
		t.Fatalf("Approve update on disabled rule = %+v (want Enabled=false), err=%v", approvedUpd, err)
	}
}

func TestProposalDedupRevisionDeleteConflictAndCrashRecovery(t *testing.T) {
	t.Parallel()
	dataDir, globalDir, wsDir := t.TempDir(), t.TempDir(), t.TempDir()
	ruleStore := rules.NewStore()
	s := New(dataDir, globalDir, ruleStore)

	if _, err := ruleStore.Save(rules.SaveRequest{
		Layer: rules.LayerWorkspace, RootDir: wsDir, Slug: "local-pref",
		Rule: rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Initial."},
	}); err != nil {
		t.Fatalf("seed rule: %v", err)
	}
	// M2: Deduplication must include expected revision, and deleting before disable returns ErrConflict.
	u1, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1", Workspace: wsDir,
		Args: contract.RememberArgs{
			Action: contract.ProposalActionUpdate, ID: "local-pref",
			Scope: contract.RuleScopeWorkspace, Body: "Fresh body.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue u1: %v", err)
	}
	if _, err := ruleStore.Save(rules.SaveRequest{
		Layer: rules.LayerWorkspace, RootDir: wsDir, Slug: "local-pref",
		Rule: rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Concurrent edit."},
	}); err != nil {
		t.Fatalf("concurrent save: %v", err)
	}
	u2, dedup, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1", Workspace: wsDir,
		Args: contract.RememberArgs{
			Action: contract.ProposalActionUpdate, ID: "local-pref",
			Scope: contract.RuleScopeWorkspace, Body: "Fresh body.",
		},
	})
	if err != nil || dedup || u2.ID == u1.ID {
		t.Fatalf("expected fresh proposal after disk revision change: u1=%s u2=%s dedup=%v err=%v", u1.ID, u2.ID, dedup, err)
	}
	dis, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1", Workspace: wsDir,
		Args: contract.RememberArgs{
			Action: contract.ProposalActionDisable, ID: "local-pref",
			Scope: contract.RuleScopeWorkspace,
		},
	})
	if err != nil {
		t.Fatalf("Enqueue disable: %v", err)
	}
	if err := ruleStore.Delete(rules.LayerWorkspace, wsDir, "local-pref", nil); err != nil {
		t.Fatalf("Delete rule: %v", err)
	}
	if _, err := s.Approve(dis.ID, contract.ApproveProposal{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("Approve disable on deleted rule err = %v, want ErrConflict", err)
	}

	// M1: Interrupted approval with overridden slug reconciles on retry and blocks Dismiss.
	pCrash, _, err := s.Enqueue(EnqueueRequest{
		SessionID: "s1", Workspace: wsDir,
		Args: contract.RememberArgs{
			Action: contract.ProposalActionCreate, ID: "orig-slug",
			Scope: contract.RuleScopeGlobal, Body: "Crash test rule.",
		},
	})
	if err != nil {
		t.Fatalf("Enqueue crash proposal: %v", err)
	}
	entries, _ := s.readLocked()
	idx := findEntryIndex(entries, pCrash.ID)
	committedTarget := cloneProposal(entries[idx].RuleProposal)
	committedTarget.Slug = "renamed-slug"
	entries[idx].Commit = &approvalCommit{Target: committedTarget}
	if err := s.writeLocked(entries); err != nil {
		t.Fatalf("write WAL entry: %v", err)
	}
	if _, err := ruleStore.Save(rules.SaveRequest{
		Layer: rules.LayerGlobal, RootDir: globalDir, Slug: "renamed-slug",
		Rule: rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Crash test rule."},
	}); err != nil {
		t.Fatalf("write committed rule: %v", err)
	}
	if _, err := s.Dismiss(pCrash.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("Dismiss after rule commit err = %v, want ErrConflict", err)
	}
	got, err := s.Get(pCrash.ID)
	if err != nil || got.Status != contract.ProposalStatusApproved || got.Slug != "renamed-slug" {
		t.Fatalf("reconciled proposal = %+v, err=%v", got, err)
	}
}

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

// A peer Daemon that holds .rule_proposals.lock keeps the queue waiting until
// it lets go.
func TestStoreWaitsForThePeerThatHoldsTheLock(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	release, err := filelock.Acquire(filepath.Join(dataDir, ".rule_proposals.lock"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := New(dataDir, t.TempDir(), nil).List("")
		done <- err
	}()
	select {
	case err := <-done:
		release()
		t.Fatalf("List returned %v while a peer held the lock", err)
	case <-time.After(100 * time.Millisecond):
	}
	release()
	if err := <-done; err != nil {
		t.Errorf("List after the release: %v", err)
	}
}

func TestStoreMakesAPrivateLockFileAndNamesTheOneItCannotOpen(t *testing.T) {
	t.Parallel()
	dataDir := filepath.Join(t.TempDir(), "made")
	if _, err := New(dataDir, t.TempDir(), nil).List(""); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{dataDir: 0o700, filepath.Join(dataDir, ".rule_proposals.lock"): 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != want {
			t.Errorf("mode of %s = %v, want %v", path, info.Mode().Perm(), want)
		}
	}

	blocked := t.TempDir()
	lock := filepath.Join(blocked, ".rule_proposals.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := New(blocked, t.TempDir(), nil).List("")
	if err == nil || !strings.HasPrefix(err.Error(), "proposals: open lock: open "+lock) {
		t.Errorf("List with a directory for a lock file = %v", err)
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
