package host_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// taskTool is a Tool with a stated Effect.
type taskTool struct {
	id     string
	effect models.ToolEffect
}

func (t taskTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: t.id, Name: t.id, Description: t.id, InputSchema: []byte(`{"type":"object"}`), Effect: t.effect}
}

func (t taskTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}, nil
}

// taskRunner is a Runner over store whose registry holds profiles, the first of
// them the default.
func taskRunner(t *testing.T, st store.Store, instance string, profiles *profile.Registry, mutate ...func(*host.Config)) *host.Runner {
	t.Helper()
	cfg := host.Config{Store: st, Instance: instance, Heartbeat: steadyLiveness, Profiles: profiles, DefaultAgent: "writer"}
	for _, m := range mutate {
		m(&cfg)
	}
	runner, err := host.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

func taskRegistry(t *testing.T, model models.Model, tools ...models.Tool) *profile.Registry {
	t.Helper()
	reg := profile.NewRegistry(nil)
	if err := reg.RegisterAgentProfileInline(profile.AgentProfile{Name: "writer", Model: model, ModelName: "m", Instruction: "You write.", Tools: tools}); err != nil {
		t.Fatal(err)
	}
	return reg
}

func requestTools(r models.ModelRequest) []string {
	var ids []string
	for _, spec := range r.Tools {
		ids = append(ids, spec.ID)
	}
	return ids
}

func TestATaskRunOpensANewSessionWithTheBackgroundOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("done"))
	reg := taskRegistry(t, model)
	if err := reg.RegisterTaskSpecInline(profile.TaskSpec{Name: "morning", Profile: "writer", Background: "Report on yesterday."}); err != nil {
		t.Fatal(err)
	}
	runner := taskRunner(t, testkit.MemStore(), "a", reg)

	first, err := runner.Run(ctx, host.RunRequest{Task: "morning", Prompt: "go"})
	if err != nil || first.SessionID == "" || first.Agent != "writer" {
		t.Fatalf("%+v, %v", first, err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"}); err != nil {
		t.Fatal(err)
	}
	for i, request := range model.Requests() {
		if instructionOf(request) != "You write.\n\nReport on yesterday." {
			t.Fatalf("request %d: instruction %q, want the profile's with the Background once after it", i, instructionOf(request))
		}
	}
	// A second Run of the Task opens another Session.
	second, err := runner.Run(ctx, host.RunRequest{Task: "morning", Prompt: "go"})
	if err != nil || second.SessionID == first.SessionID {
		t.Fatalf("%+v, %v", second, err)
	}
	rec, err := runner.Record(ctx, first.SessionID)
	if err != nil || rec.Metadata[metaAgentKey] != "writer" || !strings.Contains(rec.Metadata[host.ReservedPrefix+"task_spec"], `"name":"morning"`) {
		t.Fatalf("metadata %v, %v", rec.Metadata, err)
	}
}

func TestTheTaskSnapshotSurvivesASpecChangeAndARebuildOnAnotherInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := testkit.MemStore()
	modelA, modelB := testkit.NewFakeModel(testkit.Text("a")), testkit.NewFakeModel(testkit.Text("b"))
	regA, regB := taskRegistry(t, modelA), taskRegistry(t, modelB)
	task := func(background string) profile.TaskSpec {
		return profile.TaskSpec{Name: "daily", Profile: "writer", Background: background, Tools: []string{}}
	}
	for _, reg := range []*profile.Registry{regA, regB} {
		if err := reg.RegisterTaskSpecInline(task("v1")); err != nil {
			t.Fatal(err)
		}
	}
	a := taskRunner(t, store, "a", regA)
	b := taskRunner(t, store, "b", regB)

	opened, err := a.Run(ctx, host.RunRequest{Task: "daily", Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	// The registered spec changes, on both instances.
	if err := regA.RegisterTaskSpecInline(task("v2")); err != nil {
		t.Fatal(err)
	}
	if err := regB.RegisterTaskSpecInline(task("v3")); err != nil {
		t.Fatal(err)
	}
	// Another instance takes the Session over and builds it again.
	if _, err := b.Run(ctx, host.RunRequest{SessionID: opened.SessionID, Prompt: "next"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(ctx, host.RunRequest{SessionID: opened.SessionID, Prompt: "and again"}); err != nil {
		t.Fatal(err)
	}
	for name, model := range map[string]*testkit.FakeModel{"a": modelA, "b": modelB} {
		for _, request := range model.Requests() {
			if instructionOf(request) != "You write.\n\nv1" {
				t.Fatalf("instance %s read %q, want the snapshot's Background", name, instructionOf(request))
			}
		}
	}
	if modelB.Calls() != 1 {
		t.Fatalf("instance b ran %d times", modelB.Calls())
	}
	// A new Run of the Task reads the spec as it is now.
	if _, err := a.Run(ctx, host.RunRequest{Task: "daily", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	last, _ := modelA.LastRequest()
	if instructionOf(last) != "You write.\n\nv2" {
		t.Fatalf("a new Run read %q", instructionOf(last))
	}
}

func TestATaskSpecNarrowsTheSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("done"))
	tools := []models.Tool{taskTool{"read_a", models.ToolEffectRead}, taskTool{"read_b", models.ToolEffectRead}, taskTool{"change", models.ToolEffectWriteLocal}}
	reg := taskRegistry(t, model, tools...)
	runner := taskRunner(t, testkit.MemStore(), "a", reg)

	for name, c := range map[string]struct {
		spec profile.TaskSpec
		want []string
	}{
		"all":    {profile.TaskSpec{}, []string{"change", "read_a", "read_b"}},
		"subset": {profile.TaskSpec{Tools: []string{"read_b", "change"}}, []string{"change", "read_b"}},
		"cap":    {profile.TaskSpec{MaxEffect: models.ToolEffectRead}, []string{"read_a", "read_b"}},
		"none":   {profile.TaskSpec{Tools: []string{}}, nil},
	} {
		spec := c.spec
		spec.Name, spec.Profile = "job", "writer"
		if _, err := runner.Run(ctx, host.RunRequest{TaskSpec: &spec, Prompt: "go"}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		last, _ := model.LastRequest()
		// read_result and read_segment come with any Tool, and are the Runner's.
		got := slices.DeleteFunc(requestTools(last), func(id string) bool { return id == "read_result" || id == "read_segment" })
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: tools %v, want %v", name, got, c.want)
		}
	}
}

func TestARunRefusesAWideningTaskSpecAndWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(testkit.Text("done"))
	reg := profile.NewRegistry(nil)
	err := reg.RegisterAgentProfileInline(profile.AgentProfile{
		Name: "writer", Model: model, Tools: []models.Tool{taskTool{"read_a", models.ToolEffectRead}},
		MaxEffect: models.ToolEffectWriteLocal, RunTimeout: time.Minute, Sampling: models.Sampling{MaxTokens: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterTaskSpecInline(profile.TaskSpec{Name: "wide", Profile: "writer", MaxEffect: models.ToolEffectDestructive}); err != nil {
		t.Fatal(err)
	}
	st := testkit.MemStore()
	runner := taskRunner(t, st, "a", reg)
	for name, request := range map[string]host.RunRequest{
		"tools":       {TaskSpec: &profile.TaskSpec{Name: "w", Profile: "writer", Tools: []string{"other"}}},
		"max_effect":  {Task: "wide"},
		"run_timeout": {TaskSpec: &profile.TaskSpec{Name: "w", Profile: "writer", RunTimeout: time.Hour}},
		"max_tokens":  {TaskSpec: &profile.TaskSpec{Name: "w", Profile: "writer", Sampling: models.Sampling{MaxTokens: 101}}},
	} {
		request.Prompt = "go"
		_, err := runner.Run(ctx, request)
		var typed *models.RuntimeError
		if name == "tools" {
			// "other" is in no Catalog: refused all the same.
			if !errors.Is(err, profile.ErrUnknownName) && !errors.Is(err, profile.ErrWidens) {
				t.Errorf("%s: %v", name, err)
			}
		} else if !errors.Is(err, profile.ErrWidens) {
			t.Errorf("%s: %v", name, err)
		}
		if !errors.As(err, &typed) || !typed.NotRun || typed.Code != models.CodeInvalidArgument {
			t.Errorf("%s: %v is not a refused request", name, err)
		}
	}
	if model.Calls() != 0 {
		t.Fatalf("a refused Run called the model %d times", model.Calls())
	}
	if page, err := runner.Sessions(ctx, store.ListQuery{}); err != nil || len(page.Infos) != 0 {
		t.Fatalf("a refused Run left Sessions: %+v, %v", page, err)
	}
}

func TestATaskRunRefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	reg := taskRegistry(t, testkit.NewFakeModel(testkit.Text("done")))
	if err := reg.RegisterTaskSpecInline(profile.TaskSpec{Name: "job", Profile: "writer"}); err != nil {
		t.Fatal(err)
	}
	runner := taskRunner(t, testkit.MemStore(), "a", reg)
	existing, err := runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	spec := &profile.TaskSpec{Name: "job", Profile: "writer"}
	for name, request := range map[string]host.RunRequest{
		"both":       {Task: "job", TaskSpec: spec},
		"a session":  {Task: "job", SessionID: existing.ID},
		"an agent":   {TaskSpec: spec, Agent: "writer"},
		"unknown":    {Task: "nobody"},
		"no profile": {TaskSpec: &profile.TaskSpec{Name: "x", Profile: "nobody"}},
	} {
		request.Prompt = "go"
		_, err := runner.Run(ctx, request)
		var typed *models.RuntimeError
		if !errors.As(err, &typed) || !typed.NotRun || typed.Code != models.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A Session opened for a TaskSpec keeps its AgentProfile.
	opened, err := runner.Run(ctx, host.RunRequest{Task: "job", Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: opened.SessionID, Agent: "writer", Prompt: "again"}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("an Agent on a task Session: %v", err)
	}
}

// readBackProbe is a ReadBack that offers one Tool of its own.
type readBackProbe struct{}

func (readBackProbe) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{taskTool{"probe_read_back", models.ToolEffectRead}}, nil
}

func (readBackProbe) PageBytes() int { return 4000 }

// recordingAdmitter keeps every Admission it is asked about.
type recordingAdmitter struct {
	mu   sync.Mutex
	seen []host.Admission
}

func (a *recordingAdmitter) Admit(_ context.Context, admission host.Admission, _ host.Load) (func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen = append(a.seen, admission)
	return nil, nil
}

func TestAdmissionCarriesTheProfileAndTheTaskName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	reg := taskRegistry(t, testkit.NewFakeModel(testkit.Text("done")))
	if err := reg.RegisterTaskSpecInline(profile.TaskSpec{Name: "job", Profile: "writer"}); err != nil {
		t.Fatal(err)
	}
	admitter := &recordingAdmitter{}
	runner := taskRunner(t, testkit.MemStore(), "a", reg, func(c *host.Config) { c.Admitter = admitter })
	if _, err := runner.Run(ctx, host.RunRequest{Agent: "writer", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{Task: "job", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{TaskSpec: &profile.TaskSpec{Name: "ad hoc", Profile: "writer"}, Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	want := []host.Admission{{Agent: "writer"}, {Agent: "writer", Task: "job"}, {Agent: "writer", Task: "ad hoc"}}
	if len(admitter.seen) != len(want) {
		t.Fatalf("admitted %+v", admitter.seen)
	}
	for i := range want {
		if admitter.seen[i] != want[i] {
			t.Errorf("admission %d = %+v, want %+v", i, admitter.seen[i], want[i])
		}
	}
}

func TestRunnerRequiresProfilesAndAnUnknownDefaultIsRefused(t *testing.T) {
	t.Parallel()
	if _, err := host.New(host.Config{Store: testkit.MemStore()}); err == nil {
		t.Fatal("a Runner without Profiles was built")
	}
	reg := taskRegistry(t, testkit.NewFakeModel(testkit.Text("done")))
	runner := taskRunner(t, testkit.MemStore(), "a", reg, func(c *host.Config) { c.DefaultAgent = "" })
	if _, err := runner.Run(context.Background(), host.RunRequest{Prompt: "go"}); !errors.Is(err, host.ErrUnknownAgent) {
		t.Fatalf("no Agent and no default: %v", err)
	}
	if names := runner.AgentProfiles(); len(names) != 1 || names[0] != "writer" {
		t.Fatalf("%v", names)
	}
}
