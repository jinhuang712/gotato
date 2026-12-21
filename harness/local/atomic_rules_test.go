package local_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func hasWorkspaceNoticeContaining(req models.ModelRequest, wants ...string) bool {
	for _, m := range req.Messages {
		text := models.TextOf(m)
		if m.Role != models.RoleNotice || !strings.HasPrefix(text, "<system:workspace_context>") {
			continue
		}
		ok := true
		for _, w := range wants {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestAtomicRulesHotReloadAndSeventeenSimultaneousEdits(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.Text("r1"), testkit.Text("r2"), testkit.Text("r3"), testkit.Text("r4"),
	)
	cfg, workspace := desk(t, model)
	globalRules := filepath.Join(cfg.GlobalDir, "rules")
	wsRules := filepath.Join(workspace, ".gotato", "rules")
	for _, dir := range []string{globalRules, wsRules} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(globalRules, "no-emoji.md"), "---\nrequired: true\npriority: high\n---\nDo not use emoji.\n")
	write(t, filepath.Join(wsRules, "deepseek.md"), "---\nrequired: false\npriority: normal\n---\nPrefer DeepSeek.\n")

	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "first", model, 1)
	req1, _ := model.LastRequest()
	sys1 := req1.SystemInstructions
	if !hasWorkspaceNoticeContaining(req1, "Do not use emoji.", "Prefer DeepSeek.") {
		t.Fatalf("initial workspace_context missing atomic rules: %+v", req1.Messages)
	}

	// Single atomic rule edit -> 1 rules_changed notice, system prefix unchanged.
	write(t, filepath.Join(wsRules, "deepseek.md"), "---\nrequired: false\npriority: high\n---\nPrefer DeepSeek V4.\n")
	s.run(session.ID, "second", model, 2)
	req2, _ := model.LastRequest()
	if req2.SystemInstructions != sys1 {
		t.Fatal("system instructions mutated on atomic rule edit")
	}
	notices2 := configNotices(req2)
	if len(notices2) != 1 || !strings.Contains(notices2[0], "Prefer DeepSeek V4.") {
		t.Fatalf("single atomic edit notices = %q", notices2)
	}

	// 17 simultaneous new atomic rules -> all delivered reliably in 1 batched notice (never hitting 16-notice queue cap).
	for i := 1; i <= 17; i++ {
		slug := fmt.Sprintf("batch-%02d", i)
		write(t, filepath.Join(wsRules, slug+".md"), fmt.Sprintf("---\nrequired: true\npriority: normal\n---\nRule number %02d.\n", i))
	}
	s.run(session.ID, "third", model, 3)
	req3, _ := model.LastRequest()
	if req3.SystemInstructions != sys1 {
		t.Fatal("system instructions mutated on batched atomic rule edits")
	}
	notices3 := configNotices(req3)
	if len(notices3) != 2 {
		t.Fatalf("expected 1 prior + 1 batched notice = 2, got %d:\n%q", len(notices3), notices3)
	}
	for i := 1; i <= 17; i++ {
		want := fmt.Sprintf("Rule number %02d.", i)
		if !strings.Contains(notices3[1], want) {
			t.Fatalf("batched notice missing %q", want)
		}
	}

	// Subsequent Run with no changes emits no additional rule notice.
	s.run(session.ID, "fourth", model, 4)
	req4, _ := model.LastRequest()
	if got := configNotices(req4); len(got) != 2 {
		t.Fatalf("unexpected duplicate notices on unchanged run: %d", len(got))
	}
}
