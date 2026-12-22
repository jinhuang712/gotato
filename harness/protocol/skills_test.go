package protocol

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// skillRegistry is a Registry over a workspace that holds the skills named.
func skillRegistry(t *testing.T, names ...string) (*registry.Registry, string) {
	t.Helper()
	workspace := t.TempDir()
	for _, name := range names {
		path := filepath.Join(workspace, ".gotato", "skills", name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: " + name + "\ndescription: The " + name + " skill\n---\nbody of " + name + "\n"
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return registry.New(registry.Config{}), workspace
}

func TestSkillsAreTheOnesTheRunPinned(t *testing.T) {
	r, workspace := skillRegistry(t, "deploy", "review")
	if tools := Skills(r.Pinned("s1")); len(tools) != 0 {
		t.Errorf("a Session with no pin has %d skills, want none", len(tools))
	}
	snap, release, err := r.Pin("s1", workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	tools := Skills(snap)
	if len(tools) != 2 {
		t.Fatalf("%d skills, want 2", len(tools))
	}
	spec := tools[1].Spec()
	if spec.ID != "skill.review" || spec.Effect != models.ToolEffectRead || spec.Description != "Load a skill's instructions. The review skill" {
		t.Errorf("spec = %+v", spec)
	}
	result := call(t, tools[1], "s1", nil)
	if got := models.TextOf(models.Message{Parts: result.Content}); result.Status != models.ToolResultStatusOK || result.Metadata[contract.MetaSkill] != "review" || got != "body of review\n" {
		t.Errorf("result = %+v with %q", result, got)
	}
}

// pinnedSkills supplies a Session's skills behind call.
type pinnedSkills struct{ snap func() *registry.Snapshot }

func (s pinnedSkills) Tools(context.Context) ([]models.Tool, error) { return Skills(s.snap()), nil }

// The model loads a skill with call, and finds one by words with pick.
func TestASkillIsLoadedWithCallAndFoundWithPick(t *testing.T) {
	r, workspace := skillRegistry(t, "deploy", "review")
	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			models.ToolCall{ID: "p1", ToolID: models.PickToolName, Arguments: []byte(`{"query":"review"}`)},
			models.ToolCall{ID: "c1", ToolID: models.CallToolName, Arguments: []byte(`{"tool":"skill.deploy"}`)}),
		testkit.Text("done"))
	ctx := t.Context()
	var id models.SessionID
	s, err := core.NewSession(ctx, core.WithModel(model), core.WithPickSource(pinnedSkills{func() *registry.Snapshot { return r.Pinned(id) }}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()
	id = s.ID()
	_, release, err := r.Pin(id, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := s.Prompt(ctx, models.UserMessage("deploy it")); err != nil {
		t.Fatal(err)
	}
	request, _ := model.LastRequest()
	got := testkit.ToolResults(request)
	want := []string{`{"name":"skill.review","description":"Load a skill's instructions. The review skill","parameters":{"type":"object","properties":{}}}`, "body of deploy\n"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("the model read %q, want %q", got, want)
	}
}
