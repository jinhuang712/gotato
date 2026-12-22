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

	for _, dir := range []string{
		filepath.Join(cfg.GlobalDir, "rules"),
		filepath.Join(wsA, ".gotato", "rules"),
		filepath.Join(wsA, ".gotato", "skills", "alpha"),
		filepath.Join(wsB, ".gotato", "rules"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(cfg.GlobalDir, "rules", "no-emoji.md"), "No emoji.\n")
	write(t, filepath.Join(wsA, "data.txt"), "from-A\n")
	write(t, filepath.Join(wsA, ".gotato", "rules", "rule-a.md"), "Rule A body.\n")
	write(t, filepath.Join(wsA, ".gotato", "skills", "alpha", "SKILL.md"), skillText("alpha", "alpha body"))

	write(t, filepath.Join(wsB, "data.txt"), "from-B\n")
	write(t, filepath.Join(wsB, "AGENTS.md"), "Agents B.\n")
	write(t, filepath.Join(wsB, ".gotato", "rules", "rule-b.md"), "Rule B body.\n")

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
