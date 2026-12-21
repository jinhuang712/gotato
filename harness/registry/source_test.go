package registry

import (
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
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
		Rules: []RuleDoc{
			{Layer: LayerGlobal, Path: "db://rules/global", Text: "Always be concise."},
			{Layer: LayerWorkspace, Path: "db://rules/oc_42", Text: "Answer in Chinese."},
		},
		Skills: []SkillDoc{
			{Name: "triage", Description: "Triage customer alerts", Layer: LayerGlobal, Path: "db://skills/triage", Body: "Step 1: check logs."},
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
	if !strings.Contains(snap1.WorkspaceContext, "<workspace>\nlark:oc_42\n</workspace>") ||
		!strings.Contains(snap1.WorkspaceContext, "Always be concise.") ||
		!strings.Contains(snap1.WorkspaceContext, "triage: Triage customer alerts") {
		t.Errorf("WorkspaceContext = %q", snap1.WorkspaceContext)
	}
	body, err := snap1.SkillBody("triage")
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
		Rules: []RuleDoc{
			{Layer: LayerGlobal, Path: "db://rules/global", Text: "Always be concise and polite."},
		},
	})
	snap2, release2, err := reg.Pin("s2", "lark:oc_42")
	if err != nil {
		t.Fatalf("second Pin: %v", err)
	}
	if snap2 == snap1 || snap2.Hash == snap1.Hash {
		t.Fatalf("updated source did not build a new Snapshot")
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
