package protocol

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

func TestLoadSkillSpec(t *testing.T) {
	spec := LoadSkill(func(models.SessionID) *registry.Snapshot { return nil }).Spec()
	if spec.ID != contract.ToolLoadSkill || spec.Effect != models.ToolEffectRead || len(spec.InputSchema) == 0 {
		t.Errorf("spec = %+v", spec)
	}
}

func TestLoadSkillReturnsThePinnedBody(t *testing.T) {
	r, workspace := skillRegistry(t, "deploy", "review")
	if _, release, err := r.Pin("s1", workspace); err != nil {
		t.Fatal(err)
	} else {
		defer release()
	}
	tool := LoadSkill(r.Pinned)
	result := call(t, tool, "s1", contract.LoadSkillArgs{Name: "review"})
	if result.Status != models.ToolResultStatusOK || result.Metadata[contract.MetaSkill] != "review" {
		t.Fatalf("result = %+v", result)
	}
	if got := models.TextOf(models.Message{Parts: result.Content}); got != "body of review\n" {
		t.Errorf("body = %q", got)
	}
}

func TestLoadSkillRefusals(t *testing.T) {
	r, workspace := skillRegistry(t, "deploy", "review")
	tool := LoadSkill(r.Pinned)
	unpinned := call(t, tool, "s1", contract.LoadSkillArgs{Name: "review"})
	if unpinned.Status != models.ToolResultStatusFailed || unpinned.SafeError == "" {
		t.Errorf("no pin: %+v, want a failed result", unpinned)
	}
	_, release, err := r.Pin("s1", workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	unknown := call(t, tool, "s1", contract.LoadSkillArgs{Name: "ship"})
	if unknown.Status != models.ToolResultStatusFailed || !strings.Contains(unknown.SafeError, "deploy, review") {
		t.Errorf("unknown name: %+v, want a failed result listing deploy, review", unknown)
	}
}

// A Session's call reaches the snapshot its own Run pinned.
func TestLoadSkillThroughASession(t *testing.T) {
	r, workspace := skillRegistry(t, "deploy")
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: contract.ToolLoadSkill, Arguments: []byte(`{"name":"deploy"}`)}),
		testkit.Text("done"))
	ctx := context.Background()
	s, err := core.NewSession(ctx, core.WithModel(model), core.WithTools(LoadSkill(r.Pinned), UpdateSession(nobody)),
		core.WithContextBuilder(r.ContextBuilder()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()
	snap, release, err := r.Pin(s.ID(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := s.Prompt(ctx, models.UserMessage("deploy it")); err != nil {
		t.Fatal(err)
	}
	request, _ := model.LastRequest()
	if !strings.HasPrefix(request.SystemInstructions, snap.Instruction) {
		t.Errorf("the model did not receive the pinned instruction")
	}
	last := request.Messages[len(request.Messages)-1]
	if last.ToolResult == nil || models.TextOf(models.Message{Parts: last.ToolResult.Content}) != "body of deploy\n" {
		t.Errorf("last message = %+v, want the skill body", last)
	}
}
