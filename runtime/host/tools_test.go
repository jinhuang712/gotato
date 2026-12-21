package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// shrinkingToolSet answers with the tools it is told to.
type shrinkingToolSet struct {
	mu    sync.Mutex
	names []string
}

func (s *shrinkingToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "files"} }

func (s *shrinkingToolSet) Tools(context.Context) ([]models.Tool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var tools []models.Tool
	for _, name := range s.names {
		tools = append(tools, testkit.NewFakeTool(name, "contents"))
	}
	return tools, nil
}

// A loaded Tool that its ToolSet no longer carries is unloaded by a stored
// Event, so a second instance reads the same loaded Tools from the Record
// whatever its own ToolSet answers.
func TestAGoneToolIsUnloadedInTheRecordForEveryInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := memStore()
	set := &shrinkingToolSet{names: []string{"read"}}
	model := testkit.NewFakeModel(loadFiles(), testkit.Text("opened"), testkit.Text("second"))
	runner, err := host.New(host.Config{
		Store:    st,
		Profiles: registry(t, profile.AgentProfile{Name: "a", Model: model, ToolSets: []profile.ToolSet{{Set: set}}}), DefaultAgent: "a",
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := runner.Run(ctx, host.RunRequest{Prompt: "open the files"})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := store.Open(ctx, st.Records, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.LoadedTools(); !slices.Equal(got, []string{"files.read"}) {
		t.Fatalf("loaded after Run 1 = %v", got)
	}

	set.mu.Lock()
	set.names = []string{"stat"}
	set.mu.Unlock()
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"}); err != nil {
		t.Fatal(err)
	}
	if ids := toolIDsOf(model.Requests()[2]); slices.Contains(ids, "files.read") {
		t.Fatalf("a gone tool is still offered: %v", ids)
	}
	rec, err = store.Open(ctx, st.Records, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.LoadedTools(); len(got) != 0 {
		t.Fatalf("the Record still holds %v as loaded", got)
	}
}

// hangingToolSet never answers until its context ends.
type hangingToolSet struct{}

func (hangingToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "slow"} }

func (hangingToolSet) Tools(ctx context.Context) ([]models.Tool, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func slowRunner(t *testing.T) (*host.Runner, string) {
	t.Helper()
	agent := profile.AgentProfile{
		Name:     "a",
		Model:    testkit.NewFakeModel(testkit.Text("ok")),
		Tools:    []models.Tool{testkit.NewFakeTool("own", "x")},
		ToolSets: []profile.ToolSet{{Set: hangingToolSet{}}},
	}
	runner, err := host.New(host.Config{Store: memStore(), Profiles: registry(t, agent), DefaultAgent: agent.Name, ToolSetTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	s, err := runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	return runner, s.ID
}

// A ToolSet that does not answer cannot hold up the listing: Tools gives up
// after ToolSetTimeout and still lists the Agent's own tools, with the error.
func TestToolsReturnsWithinTheBoundWhenAToolSetHangs(t *testing.T) {
	t.Parallel()
	runner, id := slowRunner(t)
	start := time.Now()
	entries, err := runner.Tools(context.Background(), "", id)
	if time.Since(start) > 5*time.Second {
		t.Fatalf("Tools took %v", time.Since(start))
	}
	if !models.IsCode(err, models.CodeDeadlineExceeded) {
		t.Fatalf("err = %v, want deadline_exceeded", err)
	}
	if _, ok := entryOf(entries, "own"); !ok {
		t.Fatalf("entries = %+v, want the Agent's own tool", entries)
	}
}

// Switching an own tool never waits for a ToolSet, and switching a tool of a
// ToolSet that hangs is refused within the bound, so the Session lock is not
// held for a ToolSet's answer.
func TestSetToolActiveDoesNotWaitForAHangingToolSet(t *testing.T) {
	t.Parallel()
	runner, id := slowRunner(t)
	ctx := context.Background()
	start := time.Now()
	entry, err := runner.SetToolActive(ctx, id, "own", false)
	if err != nil || entry.Active {
		t.Fatalf("own = %+v, %v", entry, err)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("an own tool waited for a ToolSet: %v", time.Since(start))
	}
	start = time.Now()
	_, err = runner.SetToolActive(ctx, id, "slow.x", false)
	if !models.IsCode(err, models.CodeDeadlineExceeded) {
		t.Fatalf("err = %v, want deadline_exceeded", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("SetToolActive took %v", time.Since(start))
	}
}

func loadFiles() testkit.Script {
	arguments, _ := json.Marshal(map[string][]string{"names": {"files.read"}})
	return testkit.ToolCalls(models.ToolCall{ID: "load-1", ToolID: models.SearchToolName, Arguments: arguments})
}

func toolSetRunner(t *testing.T, st store.Store, model models.Model) *host.Runner {
	t.Helper()
	runner, err := host.New(host.Config{
		Store:    st,
		Profiles: registry(t, profile.AgentProfile{Name: "a", Model: model, ToolSets: []profile.ToolSet{{Set: filesToolSet{}}}}), DefaultAgent: "a",
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

// TestLoadedToolStaysLoadedInLaterRuns is an exit test of tool search: a
// tool the model loads in one Run is in the first request of the
// next Run, also through another Runner on the same store, and through a
// fork and a compaction.
func TestLoadedToolStaysLoadedInLaterRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := memStore()
	model := testkit.NewFakeModel(loadFiles(), testkit.Text("opened"), testkit.Text("second"),
		testkit.ToolCalls(models.ToolCall{ID: "read-1", ToolID: "files.read", Arguments: []byte(`{}`)}), testkit.Text("third"), testkit.Text("fourth"))
	runner := toolSetRunner(t, st, model)

	first, err := runner.Run(ctx, host.RunRequest{Prompt: "open the files"})
	if err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	if slices.Contains(toolIDsOf(requests[0]), "files.read") || !slices.Contains(toolIDsOf(requests[0]), models.SearchToolName) {
		t.Fatalf("Run 1 first request tools = %v", toolIDsOf(requests[0]))
	}
	if !slices.Contains(toolIDsOf(requests[1]), "files.read") {
		t.Fatalf("Run 1 second request tools = %v", toolIDsOf(requests[1]))
	}

	// Run 2, same Runner.
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "again"}); err != nil {
		t.Fatal(err)
	}
	requests = model.Requests()
	run2 := toolIDsOf(requests[2])
	if !slices.Contains(run2, "files.read") || !slices.Contains(run2, models.SearchToolName) {
		t.Fatalf("Run 2 first request tools = %v", run2)
	}

	// Run 3, a second Runner (another process) on the same store.
	other := toolSetRunner(t, st, model)
	if _, err := other.Run(ctx, host.RunRequest{SessionID: first.SessionID, Prompt: "third"}); err != nil {
		t.Fatal(err)
	}
	requests = model.Requests()
	if !slices.Contains(toolIDsOf(requests[3]), "files.read") {
		t.Fatalf("Run 3 first request tools = %v", toolIDsOf(requests[3]))
	}

	// A compaction writes a Checkpoint that keeps the load of a tool
	// the closed Segment called (Run 3 called files.read).
	if _, err := other.Compact(ctx, first.SessionID, compaction.CompactConfig{KeepMessages: 2}); err != nil {
		t.Fatal(err)
	}
	// A fork starts with it too.
	fork, err := other.Fork(ctx, host.ForkRequest{SessionID: first.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	if got := viewOf(t, st, fork.ID).LoadedTools(); !slices.Equal(got, []string{"files.read"}) {
		t.Fatalf("fork LoadedTools = %v", got)
	}
	if _, err := other.Run(ctx, host.RunRequest{SessionID: fork.ID, Prompt: "in the fork"}); err != nil {
		t.Fatal(err)
	}
	requests = model.Requests()
	if !slices.Contains(toolIDsOf(requests[5]), "files.read") {
		t.Fatalf("the fork's first request tools = %v", toolIDsOf(requests[5]))
	}
	reopened, err := store.Open(ctx, st.Records, first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.LoadedTools(); !slices.Equal(got, []string{"files.read"}) {
		t.Fatalf("after a compaction LoadedTools = %v", got)
	}
}

// TestAToolSwitchedOffForASessionIsNeverInTheCatalogOrLoaded: the Session's
// switch (SetToolActive, stored as gotato.tool.<id>) wins over loading, for a
// tool of a ToolSet too. It is the only way to set it: a client's metadata
// cannot (TestAReservedKeyIsRefused...).
func TestAToolSwitchedOffForASessionIsNeverInTheCatalogOrLoaded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(loadFiles(), testkit.Text("done"))
	st := memStore()
	runner := toolSetRunner(t, st, model)
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.SetToolActive(ctx, created.ID, "files.read", false); err != nil {
		t.Fatal(err)
	}
	result, err := runner.Run(ctx, host.RunRequest{SessionID: created.ID, Prompt: "open the files"})
	if err != nil {
		t.Fatal(err)
	}
	requests := model.Requests()
	// Nothing in the ToolSet may load, yet the search tool stays offered
	// while a catalog ToolSet is installed.
	if got := toolIDsOf(requests[0]); slices.Contains(got, "files.read") || !slices.Contains(got, models.SearchToolName) {
		t.Fatalf("tools = %v, want search_tools and no files.read", got)
	}
	rec, err := store.View(ctx, st.Records, result.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.LoadedTools(); len(got) != 0 {
		t.Fatalf("LoadedTools = %v", got)
	}
}

// twoToolSet is a ToolSet of a read tool and a write tool.
type twoToolSet struct{}

func (twoToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "files"} }

func (twoToolSet) Tools(context.Context) ([]models.Tool, error) {
	return []models.Tool{
		models.ToolWithEffect(testkit.NewFakeTool("read", "contents"), models.ToolEffectRead),
		models.ToolWithEffect(testkit.NewFakeTool("write", "done"), models.ToolEffectWriteLocal),
	}, nil
}

// downToolSet never resolves.
type downToolSet struct{}

func (downToolSet) Spec() models.ToolSetSpec { return models.ToolSetSpec{Name: "crm"} }

func (downToolSet) Tools(context.Context) ([]models.Tool, error) {
	return nil, errors.New("crm is down")
}

func entryOf(entries []host.ToolEntry, id string) (host.ToolEntry, bool) {
	i := slices.IndexFunc(entries, func(e host.ToolEntry) bool { return e.Spec.ID == id })
	if i < 0 {
		return host.ToolEntry{}, false
	}
	return entries[i], true
}

// A Session's tools can be listed and switched by ID for the tools of a
// ToolSet too: the listing says which are loaded and which are switched off,
// the switch is the metadata fact every instance reads, and a ToolSet that is
// down is shown as unavailable.
func TestAToolOfAToolSetIsListedAndSwitchedByID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := memStore()
	arguments := `{"names":["files.write"]}`
	model := testkit.NewFakeModel(
		testkit.ToolCalls(models.ToolCall{ID: "load-1", ToolID: models.SearchToolName, Arguments: []byte(arguments)}),
		testkit.Text("loaded"))
	agent := profile.AgentProfile{Name: "a", Model: model, ToolSets: []profile.ToolSet{{Set: twoToolSet{}}, {Set: downToolSet{}}}}
	runner, err := host.New(host.Config{Store: st, Profiles: registry(t, agent), DefaultAgent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	id := s.ID

	// Before anything: both tools are listed, unloaded and on; crm is unavailable.
	entries, err := runner.Tools(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"files.read", "files.write"} {
		entry, ok := entryOf(entries, want)
		if !ok || entry.ToolSet != "files" || entry.Loaded || !entry.Active {
			t.Fatalf("%s = %+v, %v; want a files tool, unloaded and active", want, entry, ok)
		}
	}
	if entry, _ := entryOf(entries, "files.write"); entry.Spec.Effect != models.ToolEffectWriteLocal {
		t.Fatalf("files.write effect = %q", entry.Spec.Effect)
	}
	if crm, ok := entryOf(entries, "crm"); !ok || !crm.Unavailable {
		t.Fatalf("crm = %+v, %v; want unavailable", crm, ok)
	}
	if _, ok := entryOf(entries, models.SearchToolName); !ok {
		t.Fatal("search_tools is not listed")
	}

	// Switch a ToolSet tool off by its ID.
	entry, err := runner.SetToolActive(ctx, id, "files.read", false)
	if err != nil || entry.Active || entry.ToolSet != "files" {
		t.Fatalf("SetToolActive off = %+v, %v", entry, err)
	}
	rec, err := store.View(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := rec.Get(metaToolKeyPrefix + "files.read"); v != "inactive" {
		t.Fatalf("metadata = %q, want inactive", v)
	}
	// Unknown names and names in a ToolSet that is down are refused.
	for _, bad := range []string{"files.nope", "crm.lookup"} {
		if _, err := runner.SetToolActive(ctx, id, bad, false); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Fatalf("SetToolActive(%s) = %v, want invalid argument", bad, err)
		}
	}
	if _, err := runner.SetToolActive(ctx, id, "crm.lookup", false); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("crm.lookup error = %v, want it to say unavailable", err)
	}

	// A Run loads files.write; the catalog the model read leaves files.read out.
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	for _, request := range model.Requests() {
		for _, spec := range request.Tools {
			if spec.ID == models.SearchToolName && strings.Contains(spec.Description, "files.read") {
				t.Fatalf("the catalog lists the switched-off files.read: %s", spec.Description)
			}
		}
	}

	// Another Runner on the same store reads the same facts.
	other, err := host.New(host.Config{Store: st, Profiles: registry(t, agent), DefaultAgent: agent.Name})
	if err != nil {
		t.Fatal(err)
	}
	entries, err = other.Tools(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := entryOf(entries, "files.read")
	write, _ := entryOf(entries, "files.write")
	if read.Active || read.Loaded || !write.Active || !write.Loaded {
		t.Fatalf("after the Run: read = %+v, write = %+v", read, write)
	}

	// A switched-off tool can be named again to switch it on.
	entry, err = other.SetToolActive(ctx, id, "files.read", true)
	if err != nil || !entry.Active {
		t.Fatalf("SetToolActive on = %+v, %v", entry, err)
	}
	entries, _ = other.Tools(ctx, "", id)
	if read, _ := entryOf(entries, "files.read"); !read.Active {
		t.Fatalf("files.read = %+v, want active", read)
	}
}

func TestAgentMaxEffectHidesToolsAboveIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lookup := testkit.NewFakeTool("lookup", "found")
	refund := testkit.NewFakeTool("refund", "refunded")
	purge := testkit.NewFakeTool("purge", "purged")
	model := testkit.NewFakeModel(
		testkit.ToolCalls(
			models.ToolCall{ID: "c1", ToolID: "lookup", Arguments: []byte(`{}`)},
			models.ToolCall{ID: "c2", ToolID: "refund", Arguments: []byte(`{}`)},
			models.ToolCall{ID: "c3", ToolID: "purge", Arguments: []byte(`{}`)},
		),
		testkit.Text("done"),
	)
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:        "capped",
		Model:       model,
		Tools:       []models.Tool{models.ToolWithEffect(lookup, models.ToolEffectRead), models.ToolWithEffect(refund, models.ToolEffectWriteExternal)},
		ToolSources: []core.ToolSource{toolList{models.ToolWithEffect(purge, models.ToolEffectDestructive)}},
		MaxEffect:   models.ToolEffectRead,
	})
	entries, err := runner.Tools(ctx, "capped", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Spec.ID != "lookup" {
		t.Fatalf("Runner.Tools = %+v, want only lookup", entries)
	}
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "capped"})
	if err != nil {
		t.Fatal(err)
	}
	// A Session cannot switch on a tool its Agent hides.
	for _, id := range []string{"refund", "purge"} {
		if _, err := runner.SetToolActive(ctx, s.ID, id, true); !models.IsCode(err, models.CodeInvalidArgument) {
			t.Fatalf("SetToolActive(%s) = %v, want an unknown tool", id, err)
		}
	}
	result, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "go"})
	if err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("Run = %+v, %v", result, err)
	}
	if lookup.Calls() != 1 || refund.Calls() != 0 || purge.Calls() != 0 {
		t.Fatalf("calls: lookup %d, refund %d, purge %d; want 1, 0, 0", lookup.Calls(), refund.Calls(), purge.Calls())
	}
	for _, request := range model.Requests() {
		// read_result and read_segment declare read, so the cap keeps them; the tools above the cap are gone.
		if len(request.Tools) != 3 || request.Tools[0].ID != "lookup" || request.Tools[1].ID != "read_result" || request.Tools[2].ID != "read_segment" {
			t.Fatalf("request tools = %+v, want only lookup, read_result and read_segment", request.Tools)
		}
	}
}

func TestAnUnknownMaxEffectIsRefusedAtRegistration(t *testing.T) {
	t.Parallel()
	err := profile.NewRegistry(nil).RegisterAgentProfileInline(profile.AgentProfile{Name: "a", Model: testkit.EchoModel{}, MaxEffect: "mutate"})
	if err == nil {
		t.Fatal("registration accepted an unknown MaxEffect")
	}
}

// A Tool ID that an Agent's Tools and one of its ToolSources both list fails
// the Agent's tool surface as a whole, as any bad Tool of a source does: a Run
// is refused with invalid_argument and so is Runner.Tools, and neither Tool
// is kept in place of the other.
func TestATwiceNamedToolFailsTheAgentsTools(t *testing.T) {
	t.Parallel()
	lookup := testkit.NewFakeTool("lookup", "found")
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:        "twice",
		Model:       testkit.NewFakeModel(testkit.Text("done")),
		Tools:       []models.Tool{lookup},
		ToolSources: []core.ToolSource{toolList{testkit.NewFakeTool("lookup", "other")}},
	})
	if _, err := runner.Run(context.Background(), host.RunRequest{Agent: "twice", Prompt: "go"}); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("Run err = %v, want invalid_argument", err)
	}
	if entries, err := runner.Tools(context.Background(), "twice", ""); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("Runner.Tools = %+v, %v, want invalid_argument", entries, err)
	}
	// The error names the Agent and the Tool ID, not the Tool.
	_, err := runner.Tools(context.Background(), "twice", "")
	if want := "host: Agent twice has two Tools with ID lookup"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Runner.Tools err = %v, want it to contain %q", err, want)
	}
}

// An unknown tool is refused before the Session is claimed: the Record is not written.
func TestSetToolActiveOnAnUnknownToolWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memStore()
	runner := recreatedRunner(t, "a", store, -1)
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Records.Log(ctx, s.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.SetToolActive(ctx, s.ID, "no.such.tool", false); !models.IsCode(err, models.CodeInvalidArgument) {
		t.Fatalf("SetToolActive = %v, want an unknown tool", err)
	}
	after, err := store.Records.Log(ctx, s.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("the log grew from %d to %d entries for an unknown tool", len(before), len(after))
	}
}

// panicSpecTool is a Tool whose Spec panics.
type panicSpecTool struct{}

func (panicSpecTool) Spec() models.ToolSpec { panic("boom-spec") }
func (panicSpecTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	return models.ToolResult{}, nil
}

// A Tool of the Agent whose Spec panics fails the listing with a code.
func TestAToolWhoseSpecPanicsFailsTheListing(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:  "boom",
		Model: testkit.NewFakeModel(testkit.Text("done")),
		Tools: []models.Tool{panicSpecTool{}},
	})
	if entries, err := runner.Tools(context.Background(), "boom", ""); !models.IsCode(err, models.CodeExtensionFailure) {
		t.Fatalf("Runner.Tools = %+v, %v, want extension_failure", entries, err)
	}
}

type sessionAwareSource struct {
	seen []models.SessionID
}

func (s *sessionAwareSource) Tools(ctx context.Context) ([]models.Tool, error) {
	id := host.SessionIDFromContext(ctx)
	s.seen = append(s.seen, id)
	if id == "" {
		return nil, nil
	}
	return []models.Tool{testkit.NewFakeTool("per_session", "tool for "+string(id))}, nil
}

func TestToolSourceReceivesSessionIDFromContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := &sessionAwareSource{}
	runner, _ := newRunner(t, profile.AgentProfile{
		Name:        "aware",
		Model:       testkit.NewFakeModel(testkit.Text("ok")),
		ToolSources: []core.ToolSource{src},
	})
	if entries, err := runner.Tools(ctx, "aware", ""); err != nil || len(entries) != 0 {
		t.Fatalf("default surface = %+v, %v, want empty without session", entries, err)
	}
	res, err := runner.Run(ctx, host.RunRequest{Agent: "aware", Prompt: "hi"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.Contains(src.seen, models.SessionID(res.SessionID)) {
		t.Fatalf("ToolSource saw %v, want %q", src.seen, res.SessionID)
	}
}
