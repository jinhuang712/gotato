package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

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

// pickOf is a reply that picks query.
func pickOf(query string) testkit.Script {
	arguments, _ := json.Marshal(map[string]string{"query": query})
	return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("pick-" + query), ToolID: models.PickToolName, Arguments: arguments})
}

// callOf is a reply that runs tool through call, with no arguments.
func callOf(tool string) testkit.Script {
	arguments, _ := json.Marshal(map[string]any{"name": tool, "parameters": map[string]string{}})
	return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("call-" + tool), ToolID: models.CallToolName, Arguments: arguments})
}

// resultsOf are the Tool Results a request holds, by call ID.
func resultsOf(request models.ModelRequest) map[models.ToolCallID]models.Message {
	results := map[models.ToolCallID]models.Message{}
	for _, message := range request.Messages {
		if message.ToolResult != nil {
			results[message.ToolResult.CallID] = message
		}
	}
	return results
}

// TestAToolSwitchedOffForASessionIsNeitherPickedNorCalled: the Session's switch
// (SetToolActive, stored as gotato.tool.<id>) holds for a tool of a ToolSet
// too. It is the only way to set it: a client's metadata cannot
// (TestAReservedKeyIsRefused...).
func TestAToolSwitchedOffForASessionIsNeitherPickedNorCalled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	model := testkit.NewFakeModel(pickOf("files.read"), callOf("files.read"), testkit.Text("done"))
	runner := toolSetRunner(t, memStore(), model)
	created, err := runner.CreateSession(ctx, host.CreateSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.SetToolActive(ctx, created.ID, "files.read", false); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: created.ID, Prompt: "open the files"}); err != nil {
		t.Fatal(err)
	}
	assertOffTool(t, model.Requests(), "files.read")
}

// assertOffTool checks the requests of a Run that picked and then called tool,
// which is switched off: pick and call stay, pick finds nothing and the call
// fails.
func assertOffTool(t *testing.T, requests []models.ModelRequest, tool string) {
	t.Helper()
	if len(requests) != 3 {
		t.Fatalf("%d requests, want 3", len(requests))
	}
	ids := toolIDsOf(requests[0])
	if slices.Contains(ids, tool) || !slices.Contains(ids, models.PickToolName) || !slices.Contains(ids, models.CallToolName) {
		t.Fatalf("tools = %v, want pick and call and no %s", ids, tool)
	}
	results := resultsOf(requests[2])
	picked := results[models.ToolCallID("pick-"+tool)]
	if got := models.TextOf(picked); got != "Nothing matches: "+tool+"." {
		t.Errorf("pick of %s = %q", tool, got)
	}
	called, ok := results[models.ToolCallID("call-"+tool)]
	if !ok || called.ToolResult.Status == models.ToolResultStatusOK || called.ToolResult.Executed {
		t.Errorf("call of %s = %+v, want a failure that ran nothing", tool, called.ToolResult)
	}
}

// The Tools of an Agent's PickSources are listed and switched by ID as those of
// its ToolSources are, and a switched-off one is neither found nor run.
func TestAToolOfAPickSourceIsListedAndSwitchedByID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	send := testkit.NewFakeTool("send", "sent")
	model := testkit.NewFakeModel(pickOf("send"), callOf("send"), testkit.Text("done"))
	runner, _ := newRunner(t, profile.AgentProfile{Name: "a", Model: model, PickSources: []core.ToolSource{toolList{send}}})
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", s.ID} {
		entries, err := runner.Tools(ctx, "a", id)
		if entry, ok := entryOf(entries, "send"); err != nil || !ok || !entry.Active {
			t.Fatalf("Tools(%q) = %+v, %v; want send, active", id, entries, err)
		}
	}
	if entry, err := runner.SetToolActive(ctx, s.ID, "send", false); err != nil || entry.Active || entry.Spec.ID != "send" {
		t.Fatalf("SetToolActive off = %+v, %v", entry, err)
	}
	entries, err := runner.Tools(ctx, "a", s.ID)
	if entry, ok := entryOf(entries, "send"); err != nil || !ok || entry.Active {
		t.Fatalf("Tools after the switch = %+v, %v; want send, switched off", entries, err)
	}
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: "send it"}); err != nil {
		t.Fatal(err)
	}
	assertOffTool(t, model.Requests(), "send")
	if send.Calls() != 0 {
		t.Errorf("send ran %d times", send.Calls())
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
// ToolSet too: the listing says which are switched off,
// the switch is the metadata fact every instance reads, and a ToolSet that is
// down is shown as unavailable.
func TestAToolOfAToolSetIsListedAndSwitchedByID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := memStore()
	model := testkit.NewFakeModel(pickOf("files.write"), testkit.Text("picked"))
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

	// Before anything: both tools are listed and on; crm is unavailable.
	entries, err := runner.Tools(ctx, "", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"files.read", "files.write"} {
		entry, ok := entryOf(entries, want)
		if !ok || entry.ToolSet != "files" || !entry.Active {
			t.Fatalf("%s = %+v, %v; want an active files tool", want, entry, ok)
		}
	}
	if entry, _ := entryOf(entries, "files.write"); entry.Spec.Effect != models.ToolEffectWriteLocal {
		t.Fatalf("files.write effect = %q", entry.Spec.Effect)
	}
	if crm, ok := entryOf(entries, "crm"); !ok || !crm.Unavailable {
		t.Fatalf("crm = %+v, %v; want unavailable", crm, ok)
	}
	for _, want := range []string{models.PickToolName, models.CallToolName} {
		if _, ok := entryOf(entries, want); !ok {
			t.Fatalf("%s is not listed", want)
		}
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

	// A Run picks files.write; the catalog the model read leaves files.read out.
	if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	for _, request := range model.Requests() {
		for _, spec := range request.Tools {
			if spec.ID == models.PickToolName && strings.Contains(spec.Description, "files.read") {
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
	if read.Active || !write.Active {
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
