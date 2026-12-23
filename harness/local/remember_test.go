package local_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestRememberCostsNothingWhileOffAndCountsAtTheNextRunOnceOn(t *testing.T) {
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

	s.run(session.ID, "hi", model, 1)
	req1, _ := model.LastRequest()
	if hasAnyText(req1, `"name":"remember"`) {
		t.Fatal("the model was told of remember while it is off")
	}

	// Turned on in the middle of a Session, it is told of at the end of the next request, and /remember works.
	on := true
	if _, err := s.client.SetExperimental(context.Background(), contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("SetExperimental(true): %v", err)
	}
	s.run(session.ID, "/remember no emoji", model, 2)
	req2, _ := model.LastRequest()
	if n := countNoticesContaining(req2, "<system:tools_offered>", `"name":"remember"`); n != 1 {
		t.Fatalf("the model was told %d times of remember once it is on, want once", n)
	}
	if got, want := asJSON(t, req2.Tools), asJSON(t, req1.Tools); got != want {
		t.Fatalf("enabling experimental.remember mid-Session mutated Tools prefix")
	}
}

func TestRememberProposesARuleAndGoesWhenTurnedOff(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		// Run 1: /remember calls remember tool (non-blocking), then replies.
		testkit.ToolCalls(through(t, "rem-1", contract.ToolRemember, contract.RememberArgs{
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
		// Run 3 (after disabling experimental.remember mid-Session): the model is told that it went, and a call of it fails.
		testkit.ToolCalls(through(t, "rem-2", contract.ToolRemember, contract.RememberArgs{
			Action: contract.ProposalActionCreate,
			ID:     "blocked-rule",
			Scope:  contract.RuleScopeGlobal,
			Body:   "Should fail while disabled.",
		})),
		testkit.Text("Understood, remember is disabled."),
		// Compaction recap response.
		testkit.Text("recap"),
		// Run 4 (after a compaction while disabled): remember is not defined again.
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
	if !hasAnyText(req1, `"name":"remember"`) {
		t.Fatal("the model was not told of remember while it is on")
	}
	tools1 := asJSON(t, req1.Tools)
	sys1 := req1.SystemInstructions

	// Restart the Daemon: the proposal persists.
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

	// Disable experimental.remember mid-Session: /remember is rejected at once,
	// and the next Run tells the model that the tool went.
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
		t.Fatal("mid-Session disable mutated the tools or the instruction (cache break)")
	}
	if n := countNoticesContaining(req3, "<system:tools_offered>", "no longer: remember"); n != 1 {
		t.Fatalf("the model was told %d times that remember went, want once: %+v", n, req3.Messages)
	}
	if !hasFailedToolResult(req3, "remember") {
		t.Fatalf("a call of remember while it is off did not fail: %+v", req3.Messages)
	}

	if err := s.client.Compact(context.Background(), session.ID); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	s.run(session.ID, "post compact", model, 7)
	req4, _ := model.LastRequest()
	if hasAnyText(req4, `"name":"remember"`) {
		t.Fatalf("the model is told of remember again after a compaction while it is off:\n%s", allMessageText(req4))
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

	// M14: Missing or null enabled field must return 400 rather than silently disabling the rule.
	for _, body := range []string{`{"scope":"workspace","workspace":` + asJSON(t, ws) + `}`, `{"scope":"workspace","workspace":` + asJSON(t, ws) + `,"enabled":null}`} {
		resp, err := http.Post(s.server.URL+"/daemon/v1/rules/use-deepseek", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST invalid SetRuleEnabled: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("POST %s status = %d, want 400", body, resp.StatusCode)
		}
	}
	stillOn, err := s.client.Rule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek")
	if err != nil || !stillOn.Enabled {
		t.Fatalf("rule disabled by malformed request: %+v, err=%v", stillOn, err)
	}

	off := false
	toggled, err := s.client.SetRuleEnabled(ctx, "use-deepseek", contract.SetRuleEnabled{
		Scope:            contract.RuleScopeWorkspace,
		Workspace:        ws,
		Enabled:          &off,
		ExpectedRevision: &saved.Revision,
	})
	if err != nil || toggled.Enabled {
		t.Fatalf("SetRuleEnabled(false) = %+v, err=%v", toggled, err)
	}

	// Stale revision delete returns 409 conflict.
	if err := s.client.DeleteRule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek", &saved.Revision); err == nil {
		t.Fatal("expected stale DeleteRule to fail with 409")
	} else {
		var ce *client.Error
		if !errors.As(err, &ce) || ce.Status != 409 {
			t.Fatalf("stale DeleteRule err = %v, want 409", err)
		}
	}

	if err := s.client.DeleteRule(ctx, contract.RuleScopeWorkspace, ws, "use-deepseek", &toggled.Revision); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}
}

// A /remember refused because the feature is off takes the Session back to no
// earlier message; once it is on, the same prompt does and is answered.
func TestRememberRejectBeforeDoesNotRewind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m1 := testkit.NewFakeModel(testkit.Text("r1"), testkit.Text("r2"), testkit.Text("r3-after-going-back"))
	cfg1, ws1 := desk(t, m1)
	s1 := start(t, cfg1)
	defer s1.close()

	sess1, err := s1.client.NewSession(ctx, contract.NewSession{Workspace: ws1})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s1.run(sess1.ID, "first message", m1, 1)
	s1.run(sess1.ID, "second message", m1, 2)

	doc, err := s1.local.Runner().Record(ctx, sess1.ID)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	userIDs := userMessageIDs(doc.Messages)
	if len(userIDs) != 2 {
		t.Fatalf("user messages = %v, want 2", userIDs)
	}
	if err := s1.client.Prompt(ctx, sess1.ID, contract.Prompt{Text: "/remember keep short", Before: string(userIDs[1])}); err == nil {
		t.Fatal("expected /remember to fail while the feature is off")
	}
	// History must remain intact (2 user messages, not rewound to 1!).
	afterDoc, err := s1.local.Runner().Record(ctx, sess1.ID)
	if err != nil || len(userMessageIDs(afterDoc.Messages)) != 2 {
		t.Fatalf("rejected /remember permanently rewound history: %+v, err=%v", userMessageIDs(afterDoc.Messages), err)
	}
	on := true
	if _, err := s1.client.SetExperimental(ctx, contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("SetExperimental(true): %v", err)
	}
	s1.prompt(sess1.ID, contract.Prompt{Text: "/remember keep short", Before: string(userIDs[1])}, m1, 3)
	reqRewound, _ := m1.LastRequest()
	if !hasAnyText(reqRewound, `"name":"remember"`) || hasAnyText(reqRewound, "second message") {
		t.Fatal("/remember in place of the second message was not given the tool, or kept the message")
	}
}

// TestRememberAttachmentsReEnableAndQueuedMessages verifies M10 and M11.
func TestRememberAttachmentsReEnableAndQueuedMessages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m2 := testkit.NewFakeModel(testkit.Text("ok1"), testkit.Text("ok2"), testkit.Text("ok3"))
	cfg2, ws2 := desk(t, m2)
	s2 := start(t, cfg2)
	defer s2.close()

	on := true
	if _, err := s2.client.SetExperimental(ctx, contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("SetExperimental(true): %v", err)
	}
	sess2, err := s2.client.NewSession(ctx, contract.NewSession{Workspace: ws2})
	if err != nil {
		t.Fatalf("NewSession 2: %v", err)
	}
	notePath := ws2 + "/notes.txt"
	write(t, notePath, "sample note\n")
	s2.prompt(sess2.ID, contract.Prompt{
		Text:        "/remember distill this",
		Attachments: []contract.Attachment{{Label: "File #1", Path: notePath}},
	}, m2, 1)
	req1, _ := m2.LastRequest()
	if !hasAnyText(req1, notePath) || !hasAnyText(req1, "distill durable Gotato behavioral rules") {
		t.Fatalf("/remember lost attachment or expansion: %+v", req1.Messages)
	}
	if got := s2.said(sess2.ID); !slices.Equal(got, []string{"/remember distill this"}) {
		t.Fatalf("the conversation shows %q, not what the person typed", got)
	}
	if got := s2.titleOf(sess2.ID); got != "/remember distill this" {
		t.Fatalf("the title is %q", got)
	}

	off := false
	if _, err := s2.client.SetExperimental(ctx, contract.SetExperimental{Remember: &off}); err != nil {
		t.Fatalf("SetExperimental(false): %v", err)
	}
	s2.run(sess2.ID, "while disabled", m2, 2)
	if _, err := s2.client.SetExperimental(ctx, contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("SetExperimental(true again): %v", err)
	}
	s2.run(sess2.ID, "after re-enable", m2, 3)
	req3, _ := m2.LastRequest()
	if n := countNoticesContaining(req3, "<system:tools_offered>", `"name":"remember"`); n != 2 {
		t.Fatalf("the model was told of remember %d times, want at the first Run and once it is on again:\n%+v", n, req3.Messages)
	}

	// M10: Queued /remember via POST /messages while a Run is active respects enablement and expands.
	started := make(chan struct{})
	release := make(chan struct{})
	var lastQueued models.ModelRequest
	calls := 0
	fnModel := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		calls++
		if calls == 1 {
			close(started)
			<-release
			return testkit.Text("first done"), nil
		}
		lastQueued = req
		return testkit.Text("second done"), nil
	})
	cfg3, ws3 := desk(t, testkit.NewFakeModel())
	cfg3.NewModel = func(string, string) (models.Model, error) { return fnModel, nil }
	s3 := start(t, cfg3)
	defer s3.close()
	if _, err := s3.client.SetExperimental(ctx, contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("SetExperimental: %v", err)
	}
	sess3, err := s3.client.NewSession(ctx, contract.NewSession{Workspace: ws3})
	if err != nil {
		t.Fatalf("NewSession 3: %v", err)
	}
	if err := s3.client.Prompt(ctx, sess3.ID, contract.Prompt{Text: "hold"}); err != nil {
		t.Fatalf("Prompt hold: %v", err)
	}
	<-started
	// Disabled mid-run: queued /remember must be rejected immediately.
	if _, err := s3.client.SetExperimental(ctx, contract.SetExperimental{Remember: &off}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := s3.client.Send(ctx, sess3.ID, contract.Message{Kind: contract.MessageFollowUp, Text: "/remember blocked"}); err == nil {
		t.Fatal("expected queued /remember while disabled to fail")
	}
	// Re-enabled: queued /remember expands cleanly for follow-up.
	if _, err := s3.client.SetExperimental(ctx, contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	sent, err := s3.client.Send(ctx, sess3.ID, contract.Message{Kind: contract.MessageFollowUp, Text: "/remember queued note"})
	if err != nil {
		t.Fatalf("Send /remember: %v", err)
	}
	if waits, _ := contract.SplitAttachments(sent.Text); waits != "/remember queued note" {
		t.Fatalf("the queue shows %q, not what the person typed", waits)
	}
	close(release)
	eventually(t, "queued /remember settled", func() bool { return s3.local.Leases().Runs == 0 })
	if !hasAnyText(lastQueued, "distill durable Gotato behavioral rules") || !hasAnyText(lastQueued, "queued note") {
		t.Fatalf("queued /remember was not expanded: %+v", lastQueued.Messages)
	}
	if got := s3.said(sess3.ID); !slices.Equal(got, []string{"hold", "/remember queued note"}) {
		t.Fatalf("the conversation shows %q, not what the person typed", got)
	}
}

// said are the person's messages as a Client shows them.
func (s *served) said(session string) []string {
	s.t.Helper()
	var out []string
	for _, item := range s.shown(session).Items() {
		if item.Kind == timeline.ItemUser {
			out = append(out, item.Text)
		}
	}
	return out
}

func (s *served) titleOf(session string) string {
	s.t.Helper()
	list, err := s.client.Sessions(context.Background())
	if err != nil {
		s.t.Fatalf("Sessions: %v", err)
	}
	for _, info := range list {
		if info.ID == session {
			return info.Title
		}
	}
	return ""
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

// In a named Workspace the Agent can change a rule of a folder it binds, which
// it is given like the Workspace's own.
func TestRememberChangesARuleOfABoundFolder(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(through(t, "rem-1", contract.ToolRemember, contract.RememberArgs{
			Action: contract.ProposalActionUpdate, ID: "style", Scope: contract.RuleScopeWorkspace, Body: "Write short sentences.",
		})),
		testkit.Text("Queued."),
	)
	cfg, folder := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	on := true
	if _, err := s.client.SetExperimental(t.Context(), contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.client.SaveRule(t.Context(), contract.SaveRule{Scope: contract.RuleScopeWorkspace, Workspace: folder, Slug: "style", Body: "Write."}); err != nil {
		t.Fatal(err)
	}
	space, err := s.client.NewWorkspace(t.Context(), contract.NewWorkspace{Name: "Letters", Folders: []string{folder}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: space.Dir})
	if err != nil {
		t.Fatal(err)
	}
	s.run(session.ID, "/remember short sentences", model, 2)
	list, err := s.client.RuleProposals(t.Context(), contract.ProposalStatusPending)
	if err != nil || len(list.Proposals) != 1 || list.Proposals[0].Workspace != folder {
		t.Fatalf("pending proposals = %+v, %v; want one for %s", list, err, folder)
	}
}
