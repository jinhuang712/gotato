package local_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestUnboundSessionDurableDefaultWorkspaceAndScopeTransitions(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "w1", contract.ToolWrite, contract.WriteArgs{Path: "note.txt", Content: "durable-note\n"})),
		testkit.Text("wrote unbound"),
		testkit.ToolCalls(call(t, "rA", contract.ToolRead, contract.ReadArgs{Path: "data.txt"})),
		testkit.Text("read A"),
		testkit.ToolCalls(call(t, "rB", contract.ToolRead, contract.ReadArgs{Path: "data.txt"})),
		testkit.Text("read B"),
		testkit.ToolCalls(call(t, "rU", contract.ToolRead, contract.ReadArgs{Path: "note.txt"})),
		testkit.Text("back unbound"),
	)
	cfg, wsA := desk(t, model)
	wsB := t.TempDir()

	writeScopes(t, cfg.GlobalDir, wsA, wsB)

	s := start(t, cfg)
	session, err := s.client.NewSession(context.Background(), contract.NewSession{})
	if err != nil {
		t.Fatalf("NewSession unbound: %v", err)
	}
	if session.Workspace != "" {
		t.Fatalf("unbound session workspace = %q, want empty", session.Workspace)
	}

	// Run 1 (unbound): writes to durable <DataDir>/workspace, not Scratchpad or $HOME.
	s.run(session.ID, "write default", model, 2)
	req1, _ := model.LastRequest()
	sys1 := req1.SystemInstructions
	if !hasWorkspaceNoticeContaining(req1, "Unbound conversation", "No emoji.") {
		t.Fatalf("unbound Run 1 missing global context: %+v", req1.Messages)
	}
	durableFile := filepath.Join(cfg.DataDir, "workspace", "note.txt")
	if data, err := os.ReadFile(durableFile); err != nil || string(data) != "durable-note\n" {
		t.Fatalf("durable default workspace file %s: %q, err=%v", durableFile, string(data), err)
	}

	// Assign folder A between Runs.
	updated, err := s.client.SetSessionWorkspace(context.Background(), session.ID, contract.SetSessionWorkspace{Workspace: wsA})
	if err != nil || updated.Workspace != wsA {
		t.Fatalf("assign wsA = %+v, err=%v", updated, err)
	}
	s.run(session.ID, "read A", model, 4)
	req2, _ := model.LastRequest()
	assertStablePrefixAndResult(t, "assign A", sys1, req2, "from-A")
	if !hasNoticeText(req2, wsA) || !hasNoticeText(req2, "Rule A body.") || !hasNoticeText(req2, "alpha: The alpha skill.") {
		t.Fatalf("assign A notices incomplete: %+v", req2.Messages)
	}

	// Switch A -> B between Runs across a Daemon restart; skill catalog refreshes to None.
	s.close()
	s = start(t, cfg)
	defer func() { s.close() }()

	if _, err := s.client.SetSessionWorkspace(context.Background(), session.ID, contract.SetSessionWorkspace{Workspace: wsB}); err != nil {
		t.Fatalf("switch wsB: %v", err)
	}
	s.run(session.ID, "read B", model, 6)
	req3, _ := model.LastRequest()
	assertStablePrefixAndResult(t, "switch B", sys1, req3, "from-B")
	if !hasNoticeText(req3, wsB) || !hasNoticeText(req3, "Rule B body.") || !hasNoticeText(req3, "<skills>\nNone.\n</skills>") {
		t.Fatalf("switch B notices incomplete: %+v", req3.Messages)
	}

	// Detach back to unbound: durable default workspace note.txt is still there.
	if _, err := s.client.SetSessionWorkspace(context.Background(), session.ID, contract.SetSessionWorkspace{Detach: true}); err != nil {
		t.Fatalf("detach: %v", err)
	}
	s.run(session.ID, "read durable", model, 8)
	req4, _ := model.LastRequest()
	assertStablePrefixAndResult(t, "detach", sys1, req4, "durable-note")
	if !hasNoticeText(req4, "Unbound conversation") {
		t.Fatalf("detach notice missing unbound marker: %+v", req4.Messages)
	}
}

// writeScopes writes a global rule, the rules, skill and data of the Workspace
// wsA, and the instructions, rule and data of wsB.
func writeScopes(t *testing.T, global, wsA, wsB string) {
	t.Helper()
	for _, dir := range []string{
		filepath.Join(global, "rules"),
		filepath.Join(wsA, ".gotato", "rules"),
		filepath.Join(wsA, ".gotato", "skills", "alpha"),
		filepath.Join(wsB, ".gotato", "rules"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(global, "rules", "no-emoji.md"), "No emoji.\n")
	write(t, filepath.Join(wsA, "data.txt"), "from-A\n")
	write(t, filepath.Join(wsA, ".gotato", "rules", "rule-a.md"), "Rule A body.\n")
	write(t, filepath.Join(wsA, ".gotato", "skills", "alpha", "SKILL.md"), skillText("alpha", "alpha body"))

	write(t, filepath.Join(wsB, "data.txt"), "from-B\n")
	write(t, filepath.Join(wsB, "AGENTS.md"), "Agents B.\n")
	write(t, filepath.Join(wsB, ".gotato", "rules", "rule-b.md"), "Rule B body.\n")
}

func assertStablePrefixAndResult(t *testing.T, label, wantSys string, req models.ModelRequest, wantToolText string) {
	t.Helper()
	if req.SystemInstructions != wantSys {
		t.Fatalf("%s: SystemInstructions mutated across scope transition", label)
	}
	for _, m := range req.Messages {
		if m.Role == models.RoleToolResult && strings.Contains(models.TextOf(m), wantToolText) {
			return
		}
	}
	t.Fatalf("%s: tool result missing %q", label, wantToolText)
}

func hasNoticeText(req models.ModelRequest, sub string) bool {
	for _, m := range req.Messages {
		if m.Role == models.RoleNotice && strings.Contains(models.TextOf(m), sub) {
			return true
		}
	}
	return false
}

// Two Daemons sharing DataDir serialize scope changes and Run admission so a
// Run never combines one workspace's instructions with another workspace's tool
// directory.
func TestTwoDaemonsSerializeScopeChangeAndRunAdmission(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "r1", contract.ToolRead, contract.ReadArgs{Path: "which.txt"})),
		testkit.Text("done"),
	)
	cfg, wsA := desk(t, model)
	wsB := t.TempDir()
	write(t, filepath.Join(wsA, "which.txt"), "marker-A\n")
	write(t, filepath.Join(wsB, "which.txt"), "marker-B\n")

	d1 := start(t, cfg)
	defer d1.close()
	d2 := start(t, cfg)
	defer d2.close()

	session, err := d1.client.NewSession(context.Background(), contract.NewSession{Workspace: wsA})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	var wg sync.WaitGroup
	var scopeErr error
	wg.Go(func() {
		_, scopeErr = d2.client.SetSessionWorkspace(context.Background(), session.ID, contract.SetSessionWorkspace{Workspace: wsB})
	})
	d1.run(session.ID, "read which", model, 2)
	wg.Wait()

	if scopeErr != nil {
		var ce *client.Error
		if !errors.As(scopeErr, &ce) || ce.Status != 409 {
			t.Fatalf("peer SetSessionWorkspace err = %v, want nil or 409 busy", scopeErr)
		}
	}
	req, _ := model.LastRequest()
	sawA := hasNoticeText(req, wsA)
	sawB := hasNoticeText(req, wsB)
	gotA := hasToolResultText(req, "marker-A")
	gotB := hasToolResultText(req, "marker-B")
	if (sawA && !gotA) || (sawB && !gotB) || (gotA == gotB) {
		t.Fatalf("instruction/tool workspace mismatch: sawA=%v sawB=%v gotA=%v gotB=%v", sawA, sawB, gotA, gotB)
	}
}

func hasToolResultText(req models.ModelRequest, sub string) bool {
	for _, m := range req.Messages {
		if m.Role == models.RoleToolResult && strings.Contains(models.TextOf(m), sub) {
			return true
		}
	}
	return false
}

// TestEmptyDataDirUnboundWorkspaceSurvivesScratchpadSweep verifies H7: when
// DataDir is empty, the temporary unbound workspace is a sibling of scratch/
// rather than nested inside it, so deleting another Session never sweeps it.
func TestEmptyDataDirUnboundWorkspaceSurvivesScratchpadSweep(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "w1", contract.ToolWrite, contract.WriteArgs{Path: "keep.txt", Content: "durable-in-temp\n"})),
		testkit.Text("wrote"),
		testkit.ToolCalls(call(t, "r1", contract.ToolRead, contract.ReadArgs{Path: "keep.txt"})),
		testkit.Text("still-there"),
	)
	cfg, _ := desk(t, model)
	cfg.DataDir = "" // exercise temporary layout
	s := start(t, cfg)
	defer s.close()

	unbound, err := s.client.NewSession(context.Background(), contract.NewSession{})
	if err != nil {
		t.Fatalf("NewSession unbound: %v", err)
	}
	other, err := s.client.NewSession(context.Background(), contract.NewSession{})
	if err != nil {
		t.Fatalf("NewSession other: %v", err)
	}
	s.run(unbound.ID, "write keep.txt", model, 2)

	// Deleting another Session triggers SweepScratch.
	if err := s.client.Delete(context.Background(), other.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	s.run(unbound.ID, "read keep.txt", model, 4)

	req, _ := model.LastRequest()
	if !hasToolResultText(req, "durable-in-temp") {
		t.Fatalf("unbound workspace file was swept after deleting another Session: %+v", req.Messages)
	}
}

// TestManualCompactionAfterScopeSwitchRestoresRequiredGlobalRule verifies H2:
// compacting away Run 1's full baseline while retaining Run 2's workspace delta
// forces Run 3 to re-emit the complete baseline including unchanged global rules.
func TestManualCompactionAfterScopeSwitchRestoresRequiredGlobalRule(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.Text("run 1 in A"),
		testkit.Text("run 2 in B"),
		testkit.Text("compaction recap"),
		testkit.Text("run 3 in B"),
	)
	cfg, wsA := desk(t, model)
	wsB := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfg.GlobalDir, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(cfg.GlobalDir, "rules", "no-emoji.md"), "---\nrequired: true\npriority: high\n---\nNever emit emoji.\n")

	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: wsA})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "first in A", model, 1)

	if _, err := s.client.SetSessionWorkspace(context.Background(), session.ID, contract.SetSessionWorkspace{Workspace: wsB}); err != nil {
		t.Fatalf("SetSessionWorkspace B: %v", err)
	}
	s.run(session.ID, "second in B", model, 2)

	if err := s.client.Compact(context.Background(), session.ID); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	s.run(session.ID, "third in B", model, 4)

	req3, _ := model.LastRequest()
	if !hasNoticeText(req3, "Never emit emoji.") {
		t.Fatalf("Run 3 after compacting away baseline lost global required rule:\n%+v", req3.Messages)
	}
	if !hasNoticeText(req3, wsB) {
		t.Fatalf("Run 3 after compacting away baseline lost workspace B context:\n%+v", req3.Messages)
	}
}

// TestRunAdmissionRefreshesStaleVersionsAndForkAcrossTwoDaemons verifies H4 & M5:
// a peer Daemon's workspace switches and runs invalidate stale cached versions
// and parent workspace facts on another local Daemon sharing DataDir.
func TestRunAdmissionRefreshesStaleVersionsAndForkAcrossTwoDaemons(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.Text("run 1 in X on d1"),
		testkit.Text("run 2 in Y on d2"),
		testkit.Text("run 3 back in X on d1"),
	)
	cfg, wsX := desk(t, model)
	wsY := t.TempDir()
	for _, dir := range []string{filepath.Join(wsX, ".gotato", "rules"), filepath.Join(wsY, ".gotato", "rules")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(wsX, ".gotato", "rules", "rx.md"), "Rule X.\n")
	write(t, filepath.Join(wsY, ".gotato", "rules", "ry.md"), "Rule Y.\n")

	d1 := start(t, cfg)
	defer d1.close()
	d2 := start(t, cfg)
	defer d2.close()

	ctx := context.Background()
	session, err := d1.client.NewSession(ctx, contract.NewSession{Workspace: wsX})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// Run 1 on d1 caches versions=V_X.
	d1.run(session.ID, "start in X", model, 1)

	// d2 switches to Y, runs in Y (advancing stored versions=V_Y), then switches back to X.
	if _, err := d2.client.SetSessionWorkspace(ctx, session.ID, contract.SetSessionWorkspace{Workspace: wsY}); err != nil {
		t.Fatalf("d2 switch Y: %v", err)
	}
	d2.run(session.ID, "work in Y", model, 2)
	if _, err := d2.client.SetSessionWorkspace(ctx, session.ID, contract.SetSessionWorkspace{Workspace: wsX}); err != nil {
		t.Fatalf("d2 switch X: %v", err)
	}

	// d1 runs next prompt: must refresh versions=V_Y under scope lock and emit delta back to X!
	d1.run(session.ID, "back in X", model, 3)
	req3, _ := model.LastRequest()
	if !hasNoticeText(req3, "Rule X.") || !hasNoticeText(req3, wsX) {
		t.Fatalf("d1 suppressed Y->X correction using stale cached versions:\n%+v", req3.Messages)
	}

	// M5: d2 detaches the Session; d1 (which cached wsX) forks historically -> must stay detached, not resurrect wsX!
	if _, err := d2.client.SetSessionWorkspace(ctx, session.ID, contract.SetSessionWorkspace{Detach: true}); err != nil {
		t.Fatalf("d2 detach: %v", err)
	}
	wholeFork, err := d1.client.Fork(ctx, session.ID, contract.Fork{})
	if err != nil || wholeFork.Workspace != "" {
		t.Fatalf("d1 whole fork after d2 detach = %+v, err=%v (want empty workspace)", wholeFork, err)
	}
	doc, err := d1.local.Runner().Record(ctx, session.ID)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	userIDs := userMessageIDs(doc.Messages)
	if len(userIDs) < 2 {
		t.Fatalf("user messages = %v, want at least 2", userIDs)
	}
	histFork, err := d1.client.Fork(ctx, session.ID, contract.Fork{Before: string(userIDs[1])})
	if err != nil || histFork.Workspace != "" {
		t.Fatalf("d1 historical fork after d2 detach = %+v, err=%v (want empty workspace)", histFork, err)
	}
}

func userMessageIDs(msgs []models.Message) []models.MessageID {
	var ids []models.MessageID
	for _, m := range msgs {
		if m.Role == models.RoleUser && m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// TestTwoDaemonFollowOnHoldsScopeLock verifies H3: cross-Daemon scope ownership
// stays held through queued follow-on Runs so a peer Daemon receives 409 busy
// instead of mutating workspace mid-follow-on.
func TestTwoDaemonFollowOnHoldsScopeLock(t *testing.T) {
	t.Parallel()
	run1Started := make(chan struct{})
	releaseRun1 := make(chan struct{})
	run2Started := make(chan struct{})
	releaseRun2 := make(chan struct{})
	calls := 0
	var callMu sync.Mutex
	fnModel := testkit.NewFuncModel(func(_ context.Context, _ models.ModelRequest) (testkit.Script, error) {
		callMu.Lock()
		calls++
		n := calls
		callMu.Unlock()
		if n == 1 {
			close(run1Started)
			<-releaseRun1
			return testkit.Text("run1-done"), nil
		}
		close(run2Started)
		<-releaseRun2
		return testkit.Text("run2-done"), nil
	})
	cfg, wsA := desk(t, testkit.NewFakeModel())
	cfg.NewModel = func(string, string) (models.Model, error) { return fnModel, nil }
	wsB := t.TempDir()

	d1 := start(t, cfg)
	defer d1.close()
	d2 := start(t, cfg)
	defer d2.close()

	ctx := context.Background()
	session, err := d1.client.NewSession(ctx, contract.NewSession{Workspace: wsA})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := d1.client.Prompt(ctx, session.ID, contract.Prompt{Text: "first"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	<-run1Started
	if _, err := d1.client.Send(ctx, session.ID, contract.Message{Kind: contract.MessageFollowUp, Text: "follow-on"}); err != nil {
		t.Fatalf("Send follow_up: %v", err)
	}
	// Peer Daemon must see 409 busy during Run 1.
	assertBusyScopeChange(t, d2.client, session.ID, wsB)
	close(releaseRun1)
	<-run2Started
	// Peer Daemon must still see 409 busy during follow-on Run 2.
	assertBusyScopeChange(t, d2.client, session.ID, wsB)
	close(releaseRun2)
	testkit.Eventually(t, "follow-on settled", func() bool { return d1.local.Leases().Runs == 0 })

	// Once the entire runLease ends, peer Daemon can switch workspace cleanly.
	updated, err := d2.client.SetSessionWorkspace(ctx, session.ID, contract.SetSessionWorkspace{Workspace: wsB})
	if err != nil || updated.Workspace != wsB {
		t.Fatalf("post-lease SetSessionWorkspace = %+v, err=%v", updated, err)
	}
}

func assertBusyScopeChange(t *testing.T, c *client.Client, sessionID, ws string) {
	t.Helper()
	_, err := c.SetSessionWorkspace(context.Background(), sessionID, contract.SetSessionWorkspace{Workspace: ws})
	var ce *client.Error
	if !errors.As(err, &ce) || ce.Status != 409 {
		t.Fatalf("peer SetSessionWorkspace err = %v, want 409 busy", err)
	}
}
