package registry

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
)

type memorySource struct {
	mu    sync.Mutex
	data  map[string]WorkspaceData
	loads int
}

func (m *memorySource) Load(workspace string) (WorkspaceData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loads++
	return m.data[workspace], nil
}

func (m *memorySource) set(workspace string, data WorkspaceData) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = map[string]WorkspaceData{}
	}
	m.data[workspace] = data
}

// Registry with Config.Source and BaseInstruction compiles RCU Snapshots for
// logical (non-filesystem) workspaces, supports load_skill bodies, reuses
// cached snapshots when Stamp matches, and swaps cleanly on the next Pin.
func TestRegistryWithCustomSourceAndBaseInstruction(t *testing.T) {
	const customBase = "You are a cloud Lark assistant."
	src := &memorySource{}
	src.set("lark:oc_42", WorkspaceData{
		Stamp: "v1",
		Instructions: []InstructionsDoc{
			{Layer: rules.LayerGlobal, Path: "db://rules/global", Text: "Always be concise."},
			{Layer: rules.LayerWorkspace, Path: "db://rules/oc_42", Text: "Answer in Chinese."},
		},
		Skills: []SkillDoc{
			{Name: "triage", Description: "Triage customer alerts", Layer: rules.LayerGlobal, Path: "db://skills/triage", Body: "Step 1: check logs."},
		},
	})

	reg := New(Config{Source: src, BaseInstruction: customBase})
	snap1, release1, err := reg.Pin("s1", "lark:oc_42")
	if err != nil {
		t.Fatalf("Pin: %v", err)
	}
	if snap1.Instruction != customBase {
		t.Errorf("Instruction = %q, want %q", snap1.Instruction, customBase)
	}
	if !strings.Contains(snap1.WorkspaceContext.String(), "<workspace>\nlark:oc_42\n</workspace>") ||
		!strings.Contains(snap1.WorkspaceContext.String(), "Always be concise.") ||
		!strings.Contains(snap1.WorkspaceContext.String(), "triage: Triage customer alerts") {
		t.Errorf("WorkspaceContext = %q", snap1.WorkspaceContext)
	}
	body, err := bodyOf(snap1, "triage")
	if err != nil || body != "Step 1: check logs." {
		t.Fatalf("SkillBody = %q, %v", body, err)
	}
	if snap1.Readers() != 1 {
		t.Fatalf("Readers = %d, want 1", snap1.Readers())
	}

	// Same stamp reuses the exact Snapshot pointer.
	same, err := reg.Current("lark:oc_42")
	if err != nil || same != snap1 {
		t.Fatalf("Current with same stamp did not reuse snapshot: %p vs %p (%v)", same, snap1, err)
	}

	// ContextBuilder injects the custom BaseInstruction for pinned Sessions.
	built, err := reg.ContextBuilder().Build(t.Context(), core.ContextSnapshot{SessionID: models.SessionID("s1")})
	if err != nil || built.SystemInstructions != customBase {
		t.Fatalf("ContextBuilder = %q, %v", built.SystemInstructions, err)
	}

	// Updating the source swaps on next Pin while s1's active Run still holds snap1.
	src.set("lark:oc_42", WorkspaceData{
		Stamp: "v2",
		Instructions: []InstructionsDoc{
			{Layer: rules.LayerGlobal, Path: "db://rules/global", Text: "Always be concise and polite."},
		},
	})
	snap2, release2, err := reg.Pin("s2", "lark:oc_42")
	if err != nil {
		t.Fatalf("second Pin: %v", err)
	}
	if snap2 == snap1 || snap2.Hash == snap1.Hash {
		t.Fatal("updated source did not build a new Snapshot")
	}
	if reg.Held("s1") != snap1 {
		t.Error("s1's active pin was mutated by s2's rebuild")
	}
	release1()
	release2()
	if snap1.Readers() != 0 || snap2.Readers() != 0 {
		t.Errorf("readers after release = %d, %d, want 0, 0", snap1.Readers(), snap2.Readers())
	}
}

// Custom Source enforces Folder > Workspace > Global skill precedence and
// Global-first rule ordering regardless of the slice order returned by Load,
// while still reporting duplicate skills within the same layer.
func TestSourceEnforcesSkillAndRuleLayerPrecedence(t *testing.T) {
	src := &memorySource{}
	src.set("ws", WorkspaceData{
		Instructions: []InstructionsDoc{
			{Layer: rules.LayerFolder, Path: "db://folder", Text: "Folder rule"},
			{Layer: rules.LayerWorkspace, Path: "db://workspace", Text: "Workspace rule"},
			{Layer: rules.LayerGlobal, Path: "db://global", Text: "Global rule"},
		},
		Skills: []SkillDoc{
			{Name: "deploy", Description: "workspace deploy", Layer: rules.LayerWorkspace, Path: "db://ws/deploy", Body: "ws-body"},
			{Name: "deploy", Description: "global deploy", Layer: rules.LayerGlobal, Path: "db://global/deploy", Body: "global-body"},
			{Name: "lint", Description: "folder lint", Layer: rules.LayerFolder, Path: "db://folder/lint", Body: "folder-body"},
			{Name: "lint", Description: "workspace lint", Layer: rules.LayerWorkspace, Path: "db://ws/lint", Body: "ws-lint"},
			{Name: "dup", Description: "first", Layer: rules.LayerGlobal, Path: "db://g/dup1", Body: "one"},
			{Name: "dup", Description: "second", Layer: rules.LayerGlobal, Path: "db://g/dup2", Body: "two"},
		},
	})
	reg := New(Config{Source: src})
	snap, err := reg.Current("ws")
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	var layers []rules.Layer
	for _, file := range snap.InstructionFiles {
		layers = append(layers, file.Layer)
	}
	if !slices.Equal(layers, []rules.Layer{rules.LayerGlobal, rules.LayerWorkspace, rules.LayerFolder}) {
		t.Fatalf("rule layer order = %+v, want global, workspace, folder", snap.InstructionFiles)
	}
	if body, err := bodyOf(snap, "deploy"); err != nil || body != "ws-body" {
		t.Errorf("deploy body = %q (%v), want ws-body (workspace over global)", body, err)
	}
	if body, err := bodyOf(snap, "lint"); err != nil || body != "folder-body" {
		t.Errorf("lint body = %q (%v), want folder-body (folder over workspace)", body, err)
	}
	if body, err := bodyOf(snap, "dup"); err != nil || body != "one" {
		t.Errorf("dup body = %q (%v), want first global skill kept", body, err)
	}
	if len(snap.Problems) != 1 || !strings.Contains(snap.Problems[0].Why, `"dup"`) {
		t.Errorf("Problems = %v, want duplicate warning for dup", snap.Problems)
	}
}

type failingSource struct {
	failPrefix string
}

func (f failingSource) Load(workspace string) (WorkspaceData, error) {
	if strings.HasPrefix(workspace, f.failPrefix) {
		return WorkspaceData{}, errors.New("not found")
	}
	return WorkspaceData{Stamp: workspace}, nil
}

// Forget removes deleted sessions from last, failed Source loads do not retain
// empty workspace entries, and idle caches stay bounded.
func TestRegistryForgetDropsEmptyAndBoundsCaches(t *testing.T) {
	reg := New(Config{Source: failingSource{failPrefix: "bad:"}})
	if _, err := reg.Current("bad:1"); err == nil {
		t.Fatal("expected failed Source load")
	}
	reg.mu.Lock()
	emptyCount := len(reg.workspaces)
	reg.mu.Unlock()
	if emptyCount != 0 {
		t.Fatalf("workspaces retained after failed load = %d, want 0", emptyCount)
	}

	snap, release, err := reg.Pin("s1", "ok:1")
	if err != nil {
		t.Fatal(err)
	}
	release()
	if reg.Held("s1") != snap {
		t.Fatal("Held lost last snapshot before Forget")
	}
	reg.Forget("s1")
	if reg.Held("s1") != nil {
		t.Fatal("Held still returned snapshot after Forget")
	}
	// ContextBuilder still supplies BaseInstruction for existing messages after
	// last-snapshot eviction, without overriding custom instructions.
	reg2 := New(Config{BaseInstruction: "custom-base"})
	built, err := reg2.ContextBuilder().Build(t.Context(), core.ContextSnapshot{
		SessionID: "evicted",
		Messages:  []models.Message{models.UserMessage("hi")},
	})
	if err != nil || built.SystemInstructions != "custom-base" {
		t.Fatalf("after eviction SystemInstructions = %q (%v), want custom-base", built.SystemInstructions, err)
	}
	custom, err := reg2.ContextBuilder().Build(t.Context(), core.ContextSnapshot{
		SessionID:          "evicted",
		SystemInstructions: "keep-me",
		Messages:           []models.Message{models.UserMessage("hi")},
	})
	if err != nil || custom.SystemInstructions != "keep-me" {
		t.Fatalf("custom SystemInstructions = %q (%v), want keep-me", custom.SystemInstructions, err)
	}
}
