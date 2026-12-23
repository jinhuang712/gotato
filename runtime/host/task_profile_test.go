package host_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// A profile replaced between Runs reaches the next Session built, and never a
// Run in flight: the Run keeps the profile it was built from through every Turn.
func TestAReplacedProfileReachesTheNextRunAndNotOneInFlight(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "probe", Arguments: []byte("{}")}),
		testkit.Text("done"),
	)
	reg := profile.NewRegistry(nil)
	profileWith := func(instruction string, tools ...models.Tool) profile.AgentProfile {
		return profile.AgentProfile{Name: "writer", Model: model, Instruction: instruction, Tools: tools}
	}
	probe := testkit.NewFakeTool("probe", "ok")
	probe.Handler = func(context.Context, models.ToolUse) (models.ToolResult, error) {
		// The service replaces the profile while the Run is between two Turns.
		if err := reg.RegisterAgentProfileInline(profileWith("two")); err != nil {
			return models.ToolResult{}, err
		}
		return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}, nil
	}
	if err := reg.RegisterAgentProfileInline(profileWith("one", probe)); err != nil {
		t.Fatal(err)
	}
	runner := taskRunner(t, testkit.MemStore(), "a", reg, func(c *host.Config) { c.Warm = host.WarmPolicy{TTL: -1} })

	first, err := runner.Run(ctx, host.RunRequest{Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	if len(requests) != 2 || instructionOf(requests[0]) != "one" || instructionOf(requests[1]) != "one" {
		t.Fatalf("the Run in flight read %d requests, first %q", len(requests), instructionOf(requests[0]))
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "next"}); err != nil {
		t.Fatal(err)
	}
	last, _ := model.LastRequest()
	if instructionOf(last) != "two" || len(last.Tools) != 0 {
		t.Fatalf("the next Run read %q with tools %v", instructionOf(last), requestTools(last))
	}
}

func TestAStoredProfileIsReadWhenASessionIsBuilt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("done"))
	catalog, err := profile.NewCatalog(map[string]models.Model{"m": model}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	reg := profile.NewRegistry(catalog)
	defs := store.NewMemoryDefinitions()
	save := func(doc string) {
		t.Helper()
		if err := defs.SaveDefinition(ctx, profile.KindAgentProfile, "writer", []byte(doc)); err != nil {
			t.Fatal(err)
		}
	}
	save(`{"model":"m","instruction":"from the store"}`)
	if err := reg.RegisterAgentProfileWithStore("writer", defs); err != nil {
		t.Fatal(err)
	}
	runner := taskRunner(t, testkit.MemStore(), "a", reg)
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	save(`{"model":"m","instruction":"edited"}`)
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"}); err != nil {
		t.Fatal(err)
	}
	if last, _ := model.LastRequest(); instructionOf(last) != "edited" {
		t.Fatalf("read %q", instructionOf(last))
	}
	// A row the Catalog cannot satisfy refuses the Run before it starts.
	save(`{"model":"nowhere"}`)
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "once more"}); !errors.Is(err, profile.ErrUnknownName) {
		t.Fatalf("%v", err)
	}
}

func TestAnAgentProfileReplacesTheReadBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("done"))
	reg := profile.NewRegistry(nil)
	for name, readBack := range map[string]core.ReadBack{"custom": readBackProbe{}, "default": nil} {
		err := reg.RegisterAgentProfileInline(profile.AgentProfile{
			Name: name, Model: model, Tools: []models.Tool{taskTool{"work", models.ToolEffectRead}}, ReadBack: readBack,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	runner := taskRunner(t, testkit.MemStore(), "a", reg)
	if _, err := runner.Run(ctx, host.RunRequest{Agent: "custom", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	last, _ := model.LastRequest()
	if got := strings.Join(requestTools(last), ","); got != "work,probe_read_back" {
		t.Fatalf("the Session offers %s; want its own ReadBack's Tool and not read_result", got)
	}
	if _, err := runner.Run(ctx, host.RunRequest{Agent: "default", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	last, _ = model.LastRequest()
	if got := strings.Join(requestTools(last), ","); !strings.Contains(got, "read_result") || strings.Contains(got, "probe_read_back") {
		t.Fatalf("the default ReadBack offers %s", got)
	}
}
