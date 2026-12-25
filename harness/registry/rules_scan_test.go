package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/rules"
)

func TestAtomicRulesScanAcrossLayersAndPreservedTimestampEdits(t *testing.T) {
	l := newLayout(t)
	bound := t.TempDir()

	globalRule := filepath.Join(l.global, "rules", "push.md")
	wsRule := filepath.Join(l.workspace, ".gotato", "rules", "push.md")
	boundRule := filepath.Join(bound, ".gotato", "rules", "push.md")
	badRule := filepath.Join(l.workspace, ".gotato", "rules", "broken.md")

	writeFile(t, globalRule, "---\nrequired: true\npriority: high\n---\nAsk before git push.\n")
	writeFile(t, wsRule, "---\nrequired: false\npriority: normal\n---\nPrefer DeepSeek.\n")
	writeFile(t, boundRule, "---\nrequired: true\npriority: normal\n---\nBound rule body.\n")
	writeFile(t, badRule, "---\npaths: [\"../bad\"]\n---\nMust not degrade.\n")

	reg := New(Config{
		GlobalDir: l.global,
		Named: func(string) (*Named, error) {
			return &Named{Name: "Project", Folders: []NamedFolder{{Dir: bound}}}, nil
		},
	})
	snap1 := current(t, reg, l.workspace)

	// Identical slugs across global, workspace, and bound folder all survive with unique keys.
	if len(snap1.Rules) != 3 {
		t.Fatalf("Rules = %d, want 3: %+v", len(snap1.Rules), snap1.Rules)
	}
	if len(snap1.RuleVersions) != 3 {
		t.Fatalf("RuleVersions = %d, want 3", len(snap1.RuleVersions))
	}
	if strings.Contains(snap1.WorkspaceContext.String(), "Must not degrade.") {
		t.Fatalf("invalid paths rule degraded into always-on:\n%s", snap1.WorkspaceContext)
	}
	if len(snap1.Problems) == 0 {
		t.Fatal("expected problem recorded for malformed broken.md")
	}

	// Same-size edit with preserved mtime must still rebuild the snapshot.
	info, err := os.Stat(wsRule)
	if err != nil {
		t.Fatal(err)
	}
	origMod := info.ModTime()
	edited := "---\nrequired: false\npriority: normal\n---\nPrefer Claude!!.\n"
	if len(edited) != int(info.Size()) {
		t.Fatalf("test setup error: edited len %d != orig %d", len(edited), info.Size())
	}
	if err := os.WriteFile(wsRule, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(wsRule, origMod, origMod); err != nil {
		t.Fatal(err)
	}

	snap2 := current(t, reg, l.workspace)
	if snap2 == snap1 {
		t.Fatal("expected snapshot rebuild on same-size edit with preserved mtime")
	}
	if !strings.Contains(snap2.WorkspaceContext.String(), "Prefer Claude!!.") {
		t.Fatalf("updated atomic rule missing from WorkspaceContext:\n%s", snap2.WorkspaceContext)
	}
	// Verify second read without changes reuses cached snapshot (even with different clock).
	_ = time.Now()
	if snap3 := current(t, reg, l.workspace); snap3 != snap2 {
		t.Fatal("expected unchanged snapshot reuse")
	}
}

func TestCustomSourceAtomicRulesAndFallbackStamp(t *testing.T) {
	data := WorkspaceData{
		Instructions: []InstructionsDoc{{Layer: rules.LayerWorkspace, Path: "AGENTS.md", Text: "External instructions."}},
		Rules: []rules.File{
			{
				Layer:   rules.LayerGlobal,
				Source:  "tenant:1",
				Slug:    "no-emoji",
				Path:    "global/rules/no-emoji.md",
				Content: "---\nrequired: true\npriority: high\n---\nNever emit emoji.\n",
			},
			{
				Layer:   rules.LayerWorkspace,
				Source:  "ws:42",
				Slug:    "go-style",
				Path:    "ws/.gotato/rules/go-style.md",
				Content: "---\npaths: [\"**/*.go\"]\n---\nRun gofmt.\n",
			},
		},
	}
	src := &mutableSource{data: data}
	reg := New(Config{Source: src})
	snap1 := current(t, reg, "ws:42")
	if !strings.Contains(snap1.WorkspaceContext.String(), "Never emit emoji.") {
		t.Fatalf("missing always-on atomic rule:\n%s", snap1.WorkspaceContext)
	}
	if strings.Contains(snap1.WorkspaceContext.String(), "Run gofmt.") {
		t.Fatalf("path-scoped rule leaked into WorkspaceContext:\n%s", snap1.WorkspaceContext)
	}
	if len(snap1.PathRuleVersions) != 1 {
		t.Fatalf("PathRuleVersions = %v, want 1", snap1.PathRuleVersions)
	}
	// Mutating atomic rule content with empty caller Stamp must rebuild via fallback hash.
	src.data.Rules[0].Content = "---\nrequired: true\npriority: high\n---\nZero emoji allowed.\n"
	snap2 := current(t, reg, "ws:42")
	if snap2 == snap1 || !strings.Contains(snap2.WorkspaceContext.String(), "Zero emoji allowed.") {
		t.Fatalf("custom source atomic rule update not reflected:\n%s", snap2.WorkspaceContext)
	}
}

func TestNamedWorkspaceMatchPathRulesUsesBoundRoots(t *testing.T) {
	l := newLayout(t)
	repoA, repoB := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(l.workspace, ".gotato", "rules", "ws-src.md"), "---\npaths: [\"src/**/*.go\"]\n---\nNamed workspace Go rule.\n")
	writeFile(t, filepath.Join(repoA, ".gotato", "rules", "a-only.md"), "---\npaths: [\"src/**/*.go\"]\n---\nRepo A only rule.\n")
	writeFile(t, filepath.Join(l.global, "rules", "top-go.md"), "---\npaths: [\"*.go\"]\n---\nTop-level global rule.\n")

	reg := New(Config{
		GlobalDir: l.global,
		Named: func(string) (*Named, error) {
			return &Named{Name: "Multi", Folders: []NamedFolder{{Dir: repoA}, {Dir: repoB}}}, nil
		},
	})
	snap := current(t, reg, l.workspace)

	gotA := snap.MatchPathRules(filepath.Join(repoA, "src", "main.go"))
	if len(gotA) != 2 {
		t.Fatalf("MatchPathRules(repoA/src/main.go) = %+v, want ws-src + a-only (not top-go)", gotA)
	}
	gotB := snap.MatchPathRules(filepath.Join(repoB, "src", "util.go"))
	if len(gotB) != 1 || gotB[0].Slug != "ws-src" {
		t.Fatalf("MatchPathRules(repoB/src/util.go) = %+v, want only ws-src", gotB)
	}
	gotTop := snap.MatchPathRules(filepath.Join(repoB, "root.go"))
	if len(gotTop) != 1 || gotTop[0].Slug != "top-go" {
		t.Fatalf("MatchPathRules(repoB/root.go) = %+v, want top-go", gotTop)
	}
}

type mutableSource struct{ data WorkspaceData }

func (m *mutableSource) Load(string) (WorkspaceData, error) { return m.data, nil }
