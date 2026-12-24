package proposals

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/rules"
)

// dirOf is the rules directory of layer in root.
func dirOf(t *testing.T, layer rules.Layer, root string) rules.Dir {
	t.Helper()
	dir, err := rules.DirOf(layer, root)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// save writes a rule to the files as a person does, apart from any proposal.
// what says which write it is when it fails.
func save(t *testing.T, what string, dir rules.Dir, slug string, r rules.Rule) {
	t.Helper()
	if _, err := dir.Save(slug, rules.AnyRevision, r); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func TestStoreEnqueueDedupApproveAndConflictDetection(t *testing.T) {
	t.Parallel()
	dataDir, globalDir, wsDir := t.TempDir(), t.TempDir(), t.TempDir()
	s := New(dataDir, globalDir)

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
	reloaded := New(dataDir, globalDir)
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
	if again, err := reloaded.Approve(p1.ID, contract.ApproveProposal{}); err != nil || again.Rule.Body != editedBody || !again.Proposal.UpdatedAt.Equal(approved.Proposal.UpdatedAt) {
		t.Fatalf("second Approve = %+v, err=%v, want the first one", again, err)
	}
	if _, err := reloaded.Approve(p1.ID, contract.ApproveProposal{Body: &p1.Body}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second Approve of another text err = %v, want ErrConflict", err)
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
	save(t, "manual Save", dirOf(t, rules.LayerGlobal, globalDir), "no-emoji", rules.Rule{Required: true, Priority: rules.PriorityHigh, Enabled: true, Body: "Manual disk edit."})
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
	s := New(dataDir, globalDir)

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
	save(t, "pre-write target rule", dirOf(t, rules.LayerGlobal, globalDir), "ask-push", rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Always ask before git push."})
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
	s := New(dataDir, globalDir)

	// A global create proposal from a bound Session preserves Workspace, so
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

	// Updating a disabled rule preserves Enabled=false.
	if _, err := dirOf(t, rules.LayerWorkspace, wsDir).SetEnabled("local-pref", rules.AnyRevision, false); err != nil {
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
	// Retargeting an update proposal must fail with ErrInvalid, never
	// clobbering another slug/scope.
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
	s := New(dataDir, globalDir)

	save(t, "seed rule", dirOf(t, rules.LayerWorkspace, wsDir), "local-pref", rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Initial."})
	// Deduplication must include the expected revision, and deleting before
	// disable returns ErrConflict.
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
	save(t, "concurrent save", dirOf(t, rules.LayerWorkspace, wsDir), "local-pref", rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Concurrent edit."})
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
	if err := dirOf(t, rules.LayerWorkspace, wsDir).Delete("local-pref", rules.AnyRevision); err != nil {
		t.Fatalf("Delete rule: %v", err)
	}
	if _, err := s.Approve(dis.ID, contract.ApproveProposal{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("Approve disable on deleted rule err = %v, want ErrConflict", err)
	}

	// An interrupted approval with overridden slug reconciles on retry and
	// blocks Dismiss.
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
	cutOffApproval(t, s, pCrash.ID, func(p *contract.RuleProposal) { p.Slug = "renamed-slug" })
	save(t, "write committed rule", dirOf(t, rules.LayerGlobal, globalDir), "renamed-slug", rules.Rule{Required: true, Priority: rules.PriorityNormal, Enabled: true, Body: "Crash test rule."})
	if _, err := s.Dismiss(pCrash.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("Dismiss after rule commit err = %v, want ErrConflict", err)
	}
	got, err := s.Get(pCrash.ID)
	if err != nil || got.Status != contract.ProposalStatusApproved || got.Slug != "renamed-slug" {
		t.Fatalf("reconciled proposal = %+v, err=%v", got, err)
	}
}

// cutOffApproval leaves the proposal id as an approval does that ended before it
// wrote the rule, with what change makes of it.
func cutOffApproval(t *testing.T, s *Store, id string, change func(p *contract.RuleProposal)) {
	t.Helper()
	err := s.open(func(q *queue) error {
		entry, err := q.find(id)
		if err != nil {
			return err
		}
		target := entry.RuleProposal
		change(&target)
		entry.Commit = &approvalCommit{Target: target}
		return q.write()
	})
	if err != nil {
		t.Fatalf("write the intent of an approval: %v", err)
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
		_, err := New(dataDir, t.TempDir()).List("")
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
	if _, err := New(dataDir, t.TempDir()).List(""); err != nil {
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
	_, err := New(blocked, t.TempDir()).List("")
	if err == nil || !strings.HasPrefix(err.Error(), "proposals: open lock: open "+lock) {
		t.Errorf("List with a directory for a lock file = %v", err)
	}
}
