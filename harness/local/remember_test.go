package local_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	s.setRemember(true)
	s.run(session.ID, "/remember no emoji", model, 2)
	req2, _ := model.LastRequest()
	if n := countNoticesContaining(req2, "<system:tools_offered>", `"name":"remember"`); n != 1 {
		t.Fatalf("the model was told %d times of remember once it is on, want once", n)
	}
	if got, want := asJSON(t, req2.Tools), asJSON(t, req1.Tools); got != want {
		t.Fatal("enabling experimental.remember mid-Session mutated Tools prefix")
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

	s.setRemember(true)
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

	s.approvesNoEmoji()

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
	s.setRemember(false)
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

// approvesNoEmoji approves the one proposal that waits, the rule no-emoji.
func (s *served) approvesNoEmoji() {
	s.t.Helper()
	list, err := s.client.RuleProposals(context.Background(), contract.ProposalStatusPending)
	if err != nil || len(list.Proposals) != 1 || list.Proposals[0].Slug != "no-emoji" {
		s.t.Fatalf("pending proposals after restart = %+v, err=%v", list, err)
	}
	approved, err := s.client.ApproveRuleProposal(context.Background(), list.Proposals[0].ID, contract.ApproveProposal{})
	if err != nil || approved.Rule.Slug != "no-emoji" {
		s.t.Fatalf("ApproveRuleProposal = %+v, err=%v", approved, err)
	}
}

// A /remember refused because the feature is off takes the Session back to no
// earlier message; once it is on, the same prompt does and is answered.
func TestRememberRejectBeforeDoesNotRewind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	model := testkit.NewFakeModel(testkit.Text("r1"), testkit.Text("r2"), testkit.Text("r3-after-going-back"))
	cfg, ws := desk(t, model)
	s := start(t, cfg)
	defer s.close()

	session, err := s.client.NewSession(ctx, contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "first message", model, 1)
	s.run(session.ID, "second message", model, 2)

	before := s.userMessages(session.ID)
	if len(before) != 2 {
		t.Fatalf("user messages = %v, want 2", before)
	}
	again := contract.Prompt{Text: "/remember keep short", Before: string(before[1])}
	if err := s.client.Prompt(ctx, session.ID, again); err == nil {
		t.Fatal("expected /remember to fail while the feature is off")
	}
	if after := s.userMessages(session.ID); !slices.Equal(after, before) {
		t.Fatalf("a refused /remember left the messages %v of %v", after, before)
	}
	s.setRemember(true)
	s.prompt(session.ID, again, model, 3)
	request, _ := model.LastRequest()
	if !hasAnyText(request, `"name":"remember"`) || hasAnyText(request, "second message") {
		t.Fatal("/remember in place of the second message was not given the tool, or kept the message")
	}
}

// A /remember gives the model what the command stands for and the files handed
// over with it, and the person sees what they typed.
func TestRememberKeepsTheFilesAndShowsWhatWasTyped(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	cfg, ws := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	s.setRemember(true)
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	const typed = "/remember distill this"
	notes := filepath.Join(ws, "notes.txt")
	write(t, notes, "sample note\n")
	s.prompt(session.ID, contract.Prompt{Text: typed, Attachments: []contract.Attachment{{Label: "File #1", Path: notes}}}, model, 1)
	request, _ := model.LastRequest()
	if !hasAnyText(request, notes) || !hasAnyText(request, rememberExpanded) {
		t.Fatalf("/remember lost the file or what it stands for: %+v", request.Messages)
	}
	if got := s.said(session.ID); !slices.Equal(got, []string{typed}) {
		t.Fatalf("the conversation shows %q, not what the person typed", got)
	}
	if got := s.titleOf(session.ID); got != typed {
		t.Fatalf("the title is %q", got)
	}
}

// A feature turned on again is told of again, though an earlier notice of it
// still stands in the Context.
func TestRememberIsToldOfAgainOnceItIsBackOn(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("ok1"), testkit.Text("ok2"), testkit.Text("ok3"))
	cfg, ws := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	s.setRemember(true)
	session, err := s.client.NewSession(t.Context(), contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "while on", model, 1)
	s.setRemember(false)
	s.run(session.ID, "while off", model, 2)
	s.setRemember(true)
	s.run(session.ID, "on again", model, 3)
	request, _ := model.LastRequest()
	if n := countNoticesContaining(request, "<system:tools_offered>", `"name":"remember"`); n != 2 {
		t.Fatalf("the model was told of remember %d times, want at the first Run and once it is on again:\n%+v", n, request.Messages)
	}
}

// A /remember queued behind a Run is refused while the feature is off, and once
// it is on, the queue shows what was typed and the model reads what it stands
// for.
func TestRememberCanBeQueued(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	started, release := make(chan struct{}), make(chan struct{})
	var last models.ModelRequest
	calls := 0
	model := testkit.NewFuncModel(func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		calls++
		if calls == 1 {
			close(started)
			<-release
		}
		last = req
		return testkit.Text("done"), nil
	})
	cfg, ws := desk(t, model)
	s := start(t, cfg)
	defer s.close()
	s.setRemember(true)
	session, err := s.client.NewSession(ctx, contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := s.client.Prompt(ctx, session.ID, contract.Prompt{Text: "hold"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	<-started
	const typed = "/remember queued note"
	followUp := contract.Message{Kind: contract.MessageFollowUp, Text: typed}
	s.setRemember(false)
	if _, err := s.client.Send(ctx, session.ID, followUp); err == nil {
		t.Fatal("a /remember was queued while the feature is off")
	}
	s.setRemember(true)
	if _, err := s.client.Send(ctx, session.ID, followUp); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if queue := s.shown(session.ID).Queue(); len(queue) != 1 || queue[0].Text != typed {
		t.Fatalf("the queue shows %+v, not what the person typed", queue)
	}
	close(release)
	testkit.Eventually(t, "the queued /remember is answered", func() bool { return s.local.Leases().Runs == 0 })
	if !hasAnyText(last, rememberExpanded) || !hasAnyText(last, "queued note") {
		t.Fatalf("the queued /remember reached the model as %+v", last.Messages)
	}
	if got := s.said(session.ID); !slices.Equal(got, []string{"hold", typed}) {
		t.Fatalf("the conversation shows %q, not what the person typed", got)
	}
}

// rememberExpanded is a part of what /remember stands for.
const rememberExpanded = "distill durable Gotato behavioral rules"

// setRemember turns the feature on or off.
func (s *served) setRemember(on bool) {
	s.t.Helper()
	state, err := s.client.SetExperimental(context.Background(), contract.SetExperimental{Remember: &on})
	if err != nil || state.Flags.Remember != on {
		s.t.Fatalf("SetExperimental(remember %v) = %+v, %v", on, state, err)
	}
}

// userMessages are the IDs of the person's messages in the Record of a Session.
func (s *served) userMessages(session string) []models.MessageID {
	s.t.Helper()
	record, err := s.local.Runner().Record(context.Background(), session)
	if err != nil {
		s.t.Fatalf("Record: %v", err)
	}
	return userMessageIDs(record.Messages)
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
	s.setRemember(true)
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
