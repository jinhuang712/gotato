package local_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func TestPathScopedRulesActivateDedupAndPreservePrefix(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		// Run 1: read + edit matching Go files in one batch, then read again (should dedup).
		testkit.ToolCalls(
			call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "pkg/foo.go"}),
			call(t, "c2", contract.ToolWrite, contract.WriteArgs{Path: "pkg/bar.go", Content: "package pkg\n"}),
		),
		testkit.ToolCalls(
			call(t, "c3", contract.ToolEdit, contract.EditArgs{Path: "pkg/bar.go", OldText: "package pkg", NewText: "package pkg // edited"}),
		),
		testkit.Text("go done"),
		// Run 2: edit dormant rule + edit activated rule; check hot reload behavior.
		testkit.Text("hot reload checked"),
	)
	cfg, ws := desk(t, model)
	wsRules := filepath.Join(ws, ".gotato", "rules")
	for _, dir := range []string{wsRules, filepath.Join(ws, "pkg")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(ws, "pkg", "foo.go"), "package pkg\n")
	write(t, filepath.Join(wsRules, "go-style.md"), "---\npaths:\n  - \"**/*.go\"\n---\nKeep Go files formatted with gofmt.\n")
	write(t, filepath.Join(wsRules, "ts-style.md"), "---\npaths:\n  - \"**/*.ts\"\n---\nUse strict TypeScript.\n")

	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	s.run(session.ID, "work on go files", model, 3)
	reqs := model.Requests()
	req1, req2, req3 := reqs[0], reqs[1], reqs[2]
	if req2.SystemInstructions != req1.SystemInstructions || req3.SystemInstructions != req1.SystemInstructions {
		t.Fatal("SystemInstructions mutated on path rule activation")
	}
	// Turn 1 must NOT include dormant path-scoped rules.
	if hasAnyText(req1, "Keep Go files formatted") || hasAnyText(req1, "Use strict TypeScript") {
		t.Fatalf("Turn 1 leaked dormant path-scoped rules: %+v", req1.Messages)
	}
	// Turn 2 must include activated Go rule once (and still not TS rule), keeping Turn 1 prefix intact.
	if got, want := asJSON(t, req2.Messages[:len(req1.Messages)]), asJSON(t, req1.Messages); got != want {
		t.Fatalf("Turn 2 broke Turn 1 message prefix")
	}
	if n := countNoticesContaining(req2, "<system:rules_activated>", "Keep Go files formatted"); n != 1 {
		t.Fatalf("Turn 2 rules_activated count = %d, want 1", n)
	}
	if hasAnyText(req2, "Use strict TypeScript") {
		t.Fatal("Turn 2 unexpectedly activated ts-style")
	}
	// Turn 3 after editing pkg/bar.go must NOT re-emit go-style.
	if n := countNoticesContaining(req3, "<system:rules_activated>", "Keep Go files formatted"); n != 1 {
		t.Fatalf("Turn 3 duplicated rules_activated: got %d, want 1", n)
	}

	// Edit both the dormant TS rule (should stay silent) and the activated Go rule (should emit rules_changed).
	write(t, filepath.Join(wsRules, "ts-style.md"), "---\npaths:\n  - \"**/*.ts\"\n---\nUse strict TypeScript v2.\n")
	write(t, filepath.Join(wsRules, "go-style.md"), "---\npaths:\n  - \"**/*.go\"\n---\nKeep Go files formatted with goimports.\n")
	// Add a brand new glob rule matching pkg/*.go — must NOT retroactively activate on earlier reads.
	write(t, filepath.Join(wsRules, "late-go.md"), "---\npaths:\n  - \"pkg/*.go\"\n---\nLate Go rule.\n")

	s.run(session.ID, "check updates", model, 4)
	req4, _ := model.LastRequest()
	if req4.SystemInstructions != req1.SystemInstructions {
		t.Fatal("SystemInstructions mutated on path rule hot reload")
	}
	if n := countNoticesContaining(req4, "<system:rules_changed>", "goimports"); n != 1 {
		t.Fatalf("activated path rule edit did not emit rules_changed: %+v", req4.Messages)
	}
	if hasAnyText(req4, "Use strict TypeScript v2") {
		t.Fatal("dormant path rule edit unexpectedly emitted notice")
	}
	if hasAnyText(req4, "Late Go rule.") {
		t.Fatal("new path rule retroactively matched historical file access")
	}
}

// A shell command that writes a matching file activates its rule as a file
// tool does, also when the command then fails; one that only reads does not.
func TestPathScopedRulesActivateOnFilesACommandChanged(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "c1", contract.ToolBash, contract.BashArgs{Command: "cat pkg/foo.go"})),
		testkit.ToolCalls(call(t, "c2", contract.ToolBash, contract.BashArgs{Command: "echo 'package pkg' > pkg/bar.go; exit 3"})),
		testkit.ToolCalls(call(t, "c3", contract.ToolBash, contract.BashArgs{Command: "echo '// more' >> pkg/bar.go"})),
		testkit.Text("done"),
	)
	cfg, ws := desk(t, model)
	wsRules := filepath.Join(ws, ".gotato", "rules")
	for _, dir := range []string{wsRules, filepath.Join(ws, "pkg")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(ws, "pkg", "foo.go"), "package pkg\n")
	write(t, filepath.Join(wsRules, "go-style.md"), "---\npaths:\n  - \"**/*.go\"\n---\nKeep Go files formatted.\n")

	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: ws})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	s.run(session.ID, "work on go files", model, 4)
	for i, want := range []int{0, 0, 1, 1} {
		if n := countNoticesContaining(model.Requests()[i], "<system:rules_activated>", "Keep Go files formatted."); n != want {
			t.Errorf("request %d holds the rule %d times, want %d", i+1, n, want)
		}
	}
}

func TestPathScopedRulesCompactionAndScopeSwitchAndScratchpad(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(
		// Run 1 in wsA: read pkg/a.go (activates global + wsA).
		testkit.ToolCalls(
			call(t, "c1", contract.ToolRead, contract.ReadArgs{Path: "pkg/a.go"}),
		),
		testkit.Text("read A"),
		// Run 2 in wsA: a second Round so Compact closes Round 1 into a Segment.
		testkit.Text("keep moving"),
		// Compaction recap response.
		testkit.Text("recap of round 1"),
		// Run 3 after compaction: read pkg/a.go again -> must re-activate!
		testkit.ToolCalls(
			call(t, "c2", contract.ToolRead, contract.ReadArgs{Path: "pkg/a.go"}),
		),
		testkit.Text("re-activated"),
		// Run 4 after switching wsA -> wsB: wsA rule retired via rules_changed, global stays, wsB dormant until read.
		testkit.ToolCalls(
			call(t, "c3", contract.ToolRead, contract.ReadArgs{Path: "pkg/b.go"}),
		),
		testkit.Text("read B"),
	)
	cfg, wsA := desk(t, model)
	wsB := t.TempDir()
	for _, dir := range []string{
		filepath.Join(cfg.GlobalDir, "rules"),
		filepath.Join(wsA, ".gotato", "rules"),
		filepath.Join(wsA, "pkg"),
		filepath.Join(wsB, ".gotato", "rules"),
		filepath.Join(wsB, "pkg"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(cfg.GlobalDir, "rules", "global-go.md"), "---\npaths:\n  - \"**/*.go\"\n---\nGlobal Go rule.\n")
	write(t, filepath.Join(wsA, ".gotato", "rules", "a-go.md"), "---\npaths:\n  - \"**/*.go\"\n---\nWorkspace A Go rule.\n")
	write(t, filepath.Join(wsA, "pkg", "a.go"), "package a\n")
	write(t, filepath.Join(wsB, ".gotato", "rules", "b-go.md"), "---\npaths:\n  - \"**/*.go\"\n---\nWorkspace B Go rule.\n")
	write(t, filepath.Join(wsB, "pkg", "b.go"), "package b\n")

	s := start(t, cfg)
	defer s.close()
	session, err := s.client.NewSession(context.Background(), contract.NewSession{Workspace: wsA})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	s.run(session.ID, "first in A", model, 2)
	reqAfterA, _ := model.LastRequest()
	if !hasAnyText(reqAfterA, "Global Go rule.") || !hasAnyText(reqAfterA, "Workspace A Go rule.") {
		t.Fatalf("Run 1 failed to activate global + wsA path rules")
	}
	s.run(session.ID, "second round before compact", model, 3)

	// Compact Session: closes Round 1 into a Segment so earlier activations leave the active tail.
	if err := s.client.Compact(context.Background(), session.ID); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	s.run(session.ID, "read A after compact", model, 6)
	reqAfterCompact, _ := model.LastRequest()
	if n := countNoticesContaining(reqAfterCompact, "<system:rules_activated>", "Workspace A Go rule."); n != 1 {
		t.Fatalf("post-compaction re-activation count = %d, want 1", n)
	}

	// Switch wsA -> wsB: wsA path rule must be retired via rules_changed; reading pkg/b.go activates wsB without re-emitting global.
	if _, err := s.client.SetSessionWorkspace(context.Background(), session.ID, contract.SetSessionWorkspace{Workspace: wsB}); err != nil {
		t.Fatalf("SetSessionWorkspace wsB: %v", err)
	}
	s.run(session.ID, "work in B", model, 8)
	reqs := model.Requests()
	reqBStart := reqs[6]
	reqBAfterRead := reqs[7]
	if n := countNoticesContaining(reqBStart, "<system:rules_changed>", "a-go"); n != 1 {
		t.Fatalf("scope switch did not retire wsA path rule:\n%+v", reqBStart.Messages)
	}
	if hasAnyText(reqBStart, "Workspace B Go rule.") {
		t.Fatal("wsB path rule leaked before touching wsB file")
	}
	if n := countNoticesContaining(reqBAfterRead, "<system:rules_activated>", "Workspace B Go rule."); n != 1 {
		t.Fatalf("wsB path rule did not activate after reading pkg/b.go")
	}
	// Global Go rule stayed active across scope switch and must not be re-activated on pkg/b.go.
	if n := countNoticesContaining(reqBAfterRead, "<system:rules_activated>", "Global Go rule."); n != 1 {
		t.Fatalf("Global Go rule activated %d times after compact, want 1", n)
	}
}

func hasAnyText(req models.ModelRequest, sub string) bool {
	for _, m := range req.Messages {
		if strings.Contains(models.TextOf(m), sub) {
			return true
		}
	}
	return false
}

func countNoticesContaining(req models.ModelRequest, prefix, sub string) int {
	n := 0
	for _, m := range req.Messages {
		text := models.TextOf(m)
		if m.Role == models.RoleNotice && strings.HasPrefix(text, prefix) && strings.Contains(text, sub) {
			n++
		}
	}
	return n
}
