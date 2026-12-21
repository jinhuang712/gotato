package local_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestRememberDisabledHasZeroSchemaTokensAndRejectsSlashCommand(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("hello"), testkit.Text("after enable"))
	cfg, ws := desk(t, model)
	s := start(t, cfg)
	defer s.close()

	state, err := s.client.Experimental(context.Background())
	if err != nil || state.Flags.Remember {
		t.Fatalf("default Experimental = %+v, err=%v", state, err)
	}

	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// /remember rejected immediately when disabled.
	if err := s.client.Prompt(context.Background(), session.ID, contract.Prompt{Text: "/remember no emoji"}); err == nil {
		t.Fatal("expected /remember to fail when experimental.remember is disabled")
	}

	// Normal Turn 1 freezes remember=off -> 0 schema tokens for remember.
	s.run(session.ID, "hi", model, 1)
	req1, _ := model.LastRequest()
	if hasTool(req1, contract.ToolRemember) {
		t.Fatal("remember tool leaked when experimental.remember is disabled")
	}

	// Enabling experimental.remember mid-Session preserves append-only prefix (no remember tool added until compaction).
	on := true
	if _, err := s.client.SetExperimental(context.Background(), contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("SetExperimental(true): %v", err)
	}
	// /remember on this frozen-off Session is cleanly refused until compaction.
	if err := s.client.Prompt(context.Background(), session.ID, contract.Prompt{Text: "/remember"}); err == nil {
		t.Fatal("expected /remember on frozen-off Session to fail before compaction")
	}
	s.run(session.ID, "second", model, 2)
	req2, _ := model.LastRequest()
	if got, want := asJSON(t, req2.Tools), asJSON(t, req1.Tools); got != want {
		t.Fatalf("enabling experimental.remember mid-Session mutated Tools prefix")
	}
}

func TestRememberFlowTombstoneHotReloadAndCompactionRebase(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		// Run 1: /remember calls remember tool (non-blocking), then replies.
		testkit.ToolCalls(call(t, "rem-1", contract.ToolRemember, contract.RememberArgs{
			Action:      contract.ProposalActionCreate,
			ID:          "no-emoji",
			Scope:       contract.RuleScopeGlobal,
			Description: "Plain prose only",
			Priority:    "high",
			Body:        "Never include emoji in responses.",
			Reason:      "User preference.",
		})),
		testkit.Text("Queued your rule proposal."),
		// Run 2 (after approval + restart): receives rules_changed hot reload for approved rule.
		testkit.Text("Got the approved rule."),
		// Run 3 (after disabling experimental.remember mid-Session): schema stays frozen as tombstone, tool call fails gracefully, tool_disabled notice delivered.
		testkit.ToolCalls(call(t, "rem-2", contract.ToolRemember, contract.RememberArgs{
			Action: contract.ProposalActionCreate,
			ID:     "blocked-rule",
			Scope:  contract.RuleScopeGlobal,
			Body:   "Should fail while disabled.",
		})),
		testkit.Text("Understood, remember is disabled."),
		// Compaction recap response.
		testkit.Text("recap"),
		// Run 4 (after compaction while disabled): remember schema is rebased out of Tools!
		testkit.Text("clean post-compaction"),
	)
	cfg, ws := desk(t, model)
	s := start(t, cfg)

	on := true
	if state, err := s.client.SetExperimental(context.Background(), contract.SetExperimental{Remember: &on}); err != nil || !state.Flags.Remember {
		t.Fatalf("SetExperimental(true) = %+v, err=%v", state, err)
	}
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	// Run 1: /remember works immediately and queues non-blocking proposal.
	s.run(session.ID, "/remember never use emoji", model, 2)
	req1, _ := model.LastRequest()
	if !hasTool(req1, contract.ToolRemember) {
		t.Fatal("remember tool missing when experimental.remember is enabled")
	}
	tools1 := asJSON(t, req1.Tools)
	sys1 := req1.SystemInstructions

	// Restart Daemon: proposal and Session's frozen remember=on both persist!
	s.close()
	s = start(t, cfg)
	defer func() { s.close() }()

	list, err := s.client.RuleProposals(context.Background(), contract.ProposalStatusPending)
	if err != nil || len(list.Proposals) != 1 || list.Proposals[0].Slug != "no-emoji" {
		t.Fatalf("pending proposals after restart = %+v, err=%v", list, err)
	}
	approved, err := s.client.ApproveRuleProposal(context.Background(), list.Proposals[0].ID, contract.ApproveProposal{})
	if err != nil || approved.Rule.Slug != "no-emoji" {
		t.Fatalf("ApproveRuleProposal = %+v, err=%v", approved, err)
	}

	// Run 2: approved rule hot-reloads via rules_changed with identical system & tool prefix.
	s.run(session.ID, "continue", model, 3)
	req2, _ := model.LastRequest()
	if req2.SystemInstructions != sys1 || asJSON(t, req2.Tools) != tools1 {
		t.Fatal("Run 2 mutated system or tool prefix")
	}
	if n := countNoticesContaining(req2, "<system:rules_changed>", "Never include emoji"); n != 1 {
		t.Fatalf("approved rule did not hot-reload on Run 2: %+v", req2.Messages)
	}

	// Disable experimental.remember mid-Session: /remember rejected immediately,
	// frozen schema stays byte-identical as tombstone, tool_disabled notice emitted.
	off := false
	if _, err := s.client.SetExperimental(context.Background(), contract.SetExperimental{Remember: &off}); err != nil {
		t.Fatalf("SetExperimental(false): %v", err)
	}
	if err := s.client.Prompt(context.Background(), session.ID, contract.Prompt{Text: "/remember another"}); err == nil {
		t.Fatal("expected /remember to be rejected immediately after disabling experimental.remember")
	}
	s.run(session.ID, "try remember", model, 5)
	req3, _ := model.LastRequest()
	if req3.SystemInstructions != sys1 || asJSON(t, req3.Tools) != tools1 {
		t.Fatal("mid-Session disable mutated frozen Tools prefix (cache break)")
	}
	if n := countNoticesContaining(req3, "<system:tool_disabled>", "remember"); n != 1 {
		t.Fatalf("mid-Session disable missing tool_disabled notice: %+v", req3.Messages)
	}
	if !hasFailedToolResult(req3, "disabled") {
		t.Fatalf("tombstone remember call did not return disabled failure: %+v", req3.Messages)
	}

	// Compact while disabled -> next Run rebases remember schema OUT of Tools!
	if err := s.client.Compact(context.Background(), session.ID); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	s.run(session.ID, "post compact", model, 7)
	req4, _ := model.LastRequest()
	if hasTool(req4, contract.ToolRemember) {
		t.Fatal("remember tool remained in Tools after compaction while disabled")
	}
}

func TestRulesHTTPRoutesCRUDAndConflict(t *testing.T) {
	t.Parallel()
	cfg, ws := desk(t, testkit.NewFakeModel(testkit.Text("ok")))
	s := start(t, cfg)
	defer s.close()

	ctx := context.Background()
	saved, err := s.client.SaveRule(ctx, contract.SaveRule{
		Scope:       contract.RuleScopeWorkspace,
		Workspace:   ws,
		Slug:        "use-deepseek",
		Description: "Prefer DeepSeek locally",
		Priority:    "high",
		Body:        "Use deepseek for local tests.",
	})
	if err != nil || saved.Slug != "use-deepseek" || !saved.Enabled || !saved.Required {
		t.Fatalf("SaveRule = %+v, err=%v", saved, err)
	}

	listed, err := s.client.Rules(ctx, ws)
	if err != nil || len(listed.Rules) != 1 || listed.Rules[0].Slug != "use-deepseek" {
		t.Fatalf("Rules = %+v, err=%v", listed, err)
	}

	got, err := s.client.Rule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek")
	if err != nil || got.Revision != saved.Revision {
		t.Fatalf("Rule = %+v, err=%v", got, err)
	}

	toggled, err := s.client.SetRuleEnabled(ctx, "use-deepseek", contract.SetRuleEnabled{
		Scope:            contract.RuleScopeWorkspace,
		Workspace:        ws,
		Enabled:          false,
		ExpectedRevision: &saved.Revision,
	})
	if err != nil || toggled.Enabled {
		t.Fatalf("SetRuleEnabled(false) = %+v, err=%v", toggled, err)
	}

	// Stale revision delete returns 409 conflict.
	if err := s.client.DeleteRule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek", saved.Revision); err == nil {
		t.Fatal("expected stale DeleteRule to fail with 409")
	} else {
		var ce *client.Error
		if !errors.As(err, &ce) || ce.Status != 409 {
			t.Fatalf("stale DeleteRule err = %v, want 409", err)
		}
	}

	if err := s.client.DeleteRule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek", toggled.Revision); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}
}

func hasTool(req models.ModelRequest, id string) bool {
	for _, spec := range req.Tools {
		if spec.ID == id {
			return true
		}
	}
	return false
}

func hasFailedToolResult(req models.ModelRequest, sub string) bool {
	for _, m := range req.Messages {
		if m.Role == models.RoleToolResult && m.ToolResult != nil && m.ToolResult.Status == models.ToolResultStatusFailed {
			if strings.Contains(m.ToolResult.SafeError, sub) || strings.Contains(models.TextOf(m), sub) {
				return true
			}
		}
	}
	return false
}
