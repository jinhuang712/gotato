package core

import (
	"context"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// aliasTool is a Tool whose ID and Name differ.
type aliasTool struct{ id, name string }

func (t aliasTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: t.id, Name: t.name, Effect: models.ToolEffectRead}
}

func (t aliasTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ran " + t.id}}}, nil
}

// A root Tool cannot take a name of the catalog: its ID or Name under an
// installed ToolSet's namespace, or pick or call. NewSession refuses it.
func TestARootToolCannotTakeANameOfTheCatalog(t *testing.T) {
	t.Parallel()
	for name, root := range map[string]models.Tool{
		"ID in a namespace":   aliasTool{id: "files.read"},
		"Name in a namespace": aliasTool{id: "local_read", name: "files.read"},
		"ID pick":             aliasTool{id: models.PickToolName},
		"Name pick":           aliasTool{id: "find", name: models.PickToolName},
		"ID call":             aliasTool{id: models.CallToolName},
		"Name call":           aliasTool{id: "run", name: models.CallToolName},
	} {
		t.Run(name, func(t *testing.T) {
			set := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
			_, err := NewSession(context.Background(), WithModel(&testModel{}), WithTools(root), WithToolSet(set))
			if !models.IsCode(err, models.CodeInvalidArgument) {
				t.Fatalf("err = %v, want invalid_argument", err)
			}
		})
	}
	// A dotted ID outside every namespace is a name of your own.
	set := &stubToolSet{name: "files", tools: []models.Tool{&docTool{id: "read"}}}
	agent, err := NewSession(context.Background(), WithModel(&testModel{}), WithTools(aliasTool{id: "payments.get_batch"}), WithToolSet(set))
	if err != nil {
		t.Fatalf("a dotted ID of your own: %v", err)
	}
	_ = agent.Close(context.Background())
}

// A declared Tool whose Name is the ID of a Tool behind call does not take its
// calls, and still answers to a Name that nothing else has.
func TestAToolBehindCallKeepsItsCalls(t *testing.T) {
	t.Parallel()
	declared := []models.Tool{aliasTool{id: "root_fetch", name: "web_fetch"}, aliasTool{id: "root_read", name: "read"}}
	model := &recordingModel{scripts: [][]models.ModelEvent{
		through("behind", `{"name":"web_fetch","parameters":{}}`),
		callTool("named", "read"),
		finalScript("done"),
	}}
	agent := newSearchSession(t, model, WithTools(declared...), WithPickSource(&dynamicTestSource{tools: []models.Tool{aliasTool{id: "web_fetch"}}}))
	runEvents(t, agent, "go")
	for request, want := range map[int][2]string{1: {"behind", "ran web_fetch"}, 2: {"named", "ran root_read"}} {
		if got := models.TextOf(models.Message{Parts: resultOf(t, model, request, want[0]).Content}); got != want[1] {
			t.Errorf("the call %s came to %q, want %q", want[0], got, want[1])
		}
	}
}

// A ToolSource that supplies a name of the catalog keeps its last set, and
// the Runs go on: an active ToolSet that grows the same name later does not
// collide with it.
func TestAToolSourceCannotTakeANameOfTheCatalog(t *testing.T) {
	t.Parallel()
	for name, taken := range map[string]models.Tool{
		"namespace": aliasTool{id: "files.read"},
		"pick":      aliasTool{id: models.PickToolName},
		"call":      aliasTool{id: models.CallToolName},
	} {
		t.Run(name, func(t *testing.T) {
			active := &flakySet{name: "files", tools: []models.Tool{&docTool{id: "write"}}}
			listed := &flakySet{name: "docs", tools: []models.Tool{&docTool{id: "find"}}}
			source := &dynamicSource{}
			model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("one"), finalScript("two"), finalScript("three")}}
			agent, err := NewSession(context.Background(), WithModel(model), WithToolSource(source), WithActiveToolSet(active), WithToolSet(listed))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			source.set(taken)
			var stages []string
			for _, event := range runEvents(t, agent, "one") {
				if e, ok := event.(ExtensionFailed); ok {
					stages = append(stages, e.Stage+"/"+string(e.Code))
				}
			}
			if !slices.Equal(stages, []string{"toolsource/invalid_argument"}) {
				t.Fatalf("warnings = %v, want the ToolSource refused", stages)
			}
			active.set([]models.Tool{&docTool{id: "write"}, &docTool{id: "read"}}, nil)
			for _, text := range []string{"two", "three"} {
				if _, err := agent.Prompt(context.Background(), models.UserMessage(text)); err != nil {
					t.Fatalf("Run %q: %v", text, err)
				}
			}
			ids := specIDs(agent.Tools())
			if !slices.Equal(ids, []string{models.CallToolName, "files.read", "files.write", models.PickToolName}) {
				t.Fatalf("Tools = %v", ids)
			}
		})
	}
}
