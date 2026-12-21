package proposals

import (
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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
