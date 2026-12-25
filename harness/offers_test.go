package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

func lastOfAll(model *testkit.FuncModel) models.ModelRequest {
	requests := model.Requests()
	return requests[len(requests)-1]
}

// checkGrows checks that next starts with everything prev held: the same tools
// and instruction, byte for byte, and prev's messages before its own.
func checkGrows(t *testing.T, step string, prev, next models.ModelRequest) {
	t.Helper()
	if !bytes.Equal(marshalTools(t, prev.Tools), marshalTools(t, next.Tools)) || prev.SystemInstructions != next.SystemInstructions {
		t.Errorf("%s: the tools or the instruction changed", step)
	}
	before, _ := json.Marshal(prev.Messages)
	after, _ := json.Marshal(next.Messages[:min(len(prev.Messages), len(next.Messages))])
	if !bytes.Equal(before, after) {
		t.Errorf("%s: the messages sent before changed", step)
	}
}

// Whatever comes, changes or goes between two Runs, a request holds the one
// before it: the model is told at the end, and calls what it was told of.
func TestAChangeOfServersOnlyAppends(t *testing.T) {
	t.Parallel()
	fix, more := newFakeServer(echoTool{}), newFakeServer(echoTool{})
	model := testkit.NewFakeModel(
		testkit.Text("no server"),
		testkit.ToolCalls(through(t, "added", "fix.echo", map[string]any{"text": "late"})), testkit.Text("one server"),
		testkit.ToolCalls(through(t, "second", "more.echo", map[string]any{"text": "too"})), testkit.Text("two servers"),
		testkit.ToolCalls(through(t, "gone", "fix.echo", map[string]any{"text": "gone"})), testkit.Text("one again"),
		testkit.ToolCalls(through(t, "same", "more.echo", map[string]any{"text": "still"})), testkit.Text("nothing new"),
	)
	r, provider := mcpRig(t, nil, withModel(model))
	s := r.create(t.TempDir())
	for i, step := range []struct {
		servers map[string]*fakeServer
		told    []string
	}{
		{nil, nil},
		{map[string]*fakeServer{"fix": fix}, []string{"fix.echo"}},
		{map[string]*fakeServer{"fix": fix, "more": more}, []string{"fix.echo", "more.echo"}},
		{map[string]*fakeServer{"more": more}, []string{"more.echo"}},
		{map[string]*fakeServer{"more": more}, []string{"more.echo"}},
	} {
		provider.edit(step.servers)
		r.completes(s.ID, contract.Prompt{Text: fmt.Sprintf("prompt %d", i)}, i+1)
		if sent, _ := model.LastRequest(); !slices.Equal(offertest.OfServers(sent), step.told) {
			t.Errorf("Run %d tells of the tools %q, want %q", i+1, offertest.OfServers(sent), step.told)
		}
	}
	requests := model.Requests()
	for i, next := range requests[1:] {
		checkGrows(t, fmt.Sprintf("request %d", i+2), requests[i], next)
	}
	last := requests[len(requests)-1]
	if got := []string{toolResultText(last, "added"), toolResultText(last, "second"), toolResultText(last, "same")}; !slices.Equal(got, []string{"echo: late", "echo: too", "echo: still"}) {
		t.Errorf("the calls in the first Turn of a Run answered %q", got)
	}
	if got := toolResultError(last, "gone"); got == "" || strings.HasPrefix(got, "echo:") {
		t.Errorf("a call of a tool that went answered %q, want a failure", got)
	}
	if got := offertest.Notices(last, "no longer: fix.echo"); got != 1 {
		t.Errorf("the model was told %d times that fix.echo went, want once", got)
	}
}

// A Session with no server on is sent what a Harness with no provider sends,
// byte for byte.
func TestASessionWithNoServerPaysNothingForMCP(t *testing.T) {
	t.Parallel()
	request := func(edit func(*testConfig)) []byte {
		model := testkit.NewFakeModel(testkit.Text("done"))
		r := newRig(t, model, func(c *testConfig) {
			withModel(model)(c)
			edit(c)
		})
		s := r.create("")
		r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
		sent, _ := model.LastRequest()
		var texts []string
		for _, m := range sent.Messages {
			texts = append(texts, string(m.Role)+": "+models.TextOf(m))
		}
		return append(marshalTools(t, sent.Tools), sent.SystemInstructions+strings.Join(texts, "\n")...)
	}
	off := newFakeServer(echoTool{})
	off.off = true
	provider := newFakeProvider(t, map[string]*fakeServer{"off": off})
	with, without := request(func(c *testConfig) { c.ToolProvider = provider }), request(func(*testConfig) {})
	if !bytes.Equal(with, without) {
		t.Errorf("with no server on, the model is sent\n%s\nand a Harness with no provider sends\n%s", with, without)
	}
}

// The model is told of exactly the tools of Gotato's own that call finds for
// its Session, in one notice.
func TestTheNoticeNamesTheToolsThatCallFinds(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("done"))
	r := newRig(t, model, func(c *testConfig) { c.InternalTools = []models.Tool{stubTool{id: contract.ToolWebSearch}} })
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "hi"}, 1)
	request, _ := model.LastRequest()
	var want []string
	internal, err := r.h.internalTools(models.SessionID(s.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range internal {
		want = append(want, tool.Spec().ID)
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(offertest.Told(request))); !slices.Equal(got, want) || !slices.Contains(got, contract.ToolWebSearch) {
		t.Errorf("the model is told of %q, and call finds %q", got, want)
	}
	if got := offertest.Notices(request, ""); got != 1 {
		t.Errorf("%d notices tell of them, want 1", got)
	}
}

// A notice that a stopped Run left waiting is not written again.
func TestAWaitingNoticeOfToolsIsNotRepeated(t *testing.T) {
	t.Parallel()
	dir, head := t.TempDir(), core.NewHeader("s1", "run-1", 1)
	tool := stubTool{id: contract.ToolWebSearch}
	letter, _ := postoffice.ToolsOffered("s1", postoffice.InternalOffers, nil, offersOf([]models.Tool{tool}))
	seed(t, dir, "s1", core.RunStarted{Header: head}, core.RunEnded{Header: head, Status: core.RunStatusFailed},
		queuedNotice(letter))
	model := testkit.NewFakeModel(testkit.Text("done"))
	r := newRig(t, model, func(c *testConfig) { c.DataDir, c.InternalTools = dir, []models.Tool{tool} })
	r.completes("s1", contract.Prompt{Text: "go on"}, 1)
	const line = `"name":"` + contract.ToolWebSearch + `"`
	if sent, _ := model.LastRequest(); offertest.Notices(sent, line) != 1 {
		t.Errorf("the request holds %d notices of the tool, want the one that waited", offertest.Notices(sent, line))
	}
}

// A spawned Session is told of the tools by its own conversation: a fresh one at
// its first Turn, and a fork by the notice it was made with.
func TestASpawnedSessionRunsAToolOfAServer(t *testing.T) {
	t.Parallel()
	for _, how := range []string{contract.SpawnContextFresh, contract.SpawnContextFork} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			spawn := through(t, "s1", contract.ToolSpawn, contract.SpawnArgs{Prompt: "ask the server", Context: how})
			model := testkit.NewFakeModel(testkit.ToolCalls(spawn),
				testkit.ToolCalls(through(t, "c1", "fix.echo", map[string]any{"text": how})), testkit.Text("child done"), testkit.Text("done"))
			r, _ := mcpRig(t, map[string]*fakeServer{"fix": newFakeServer(echoTool{})}, withModel(model))
			s := r.create(t.TempDir())
			r.completes(s.ID, contract.Prompt{Text: "hand it over"}, 1)
			child := model.Requests()[2]
			if got := toolResultText(child, "c1"); got != "echo: "+how || offertest.Notices(child, `"name":"fix.echo"`) != 1 {
				t.Errorf("the call answered %q after %d notices, want its echo after 1", got, offertest.Notices(child, `"name":"fix.echo"`))
			}
		})
	}
}

// A Run lists its servers once, and a definition that changes meanwhile is told
// of at the next Run, once.
func TestAChangedDefinitionCountsAtTheNextRun(t *testing.T) {
	t.Parallel()
	tool := lookupTool()
	server := newFakeServer(tool)
	var listed []int32
	model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		listed = append(listed, server.lists.Load())
		if len(testkit.ToolResults(request)) > 0 {
			return testkit.Text("done"), nil
		}
		tool.change(func(spec *models.ToolSpec) { spec.Description = "Read a record of the archive." })
		return testkit.ToolCalls(through(t, "c1", "fix.lookup", map[string]any{"id": 1})), nil
	})
	r, _ := mcpRig(t, map[string]*fakeServer{"fix": server}, withModel(model))
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	r.completes(s.ID, contract.Prompt{Text: "third"}, 3)
	requests := model.Requests()
	if listed[0] != listed[1] {
		t.Errorf("the servers were listed %d times by the first request and %d by the second of a Run", listed[0], listed[1])
	}
	for i, want := range []int{0, 0, 1, 1} {
		if got := offertest.Notices(requests[i], "archive"); got != want {
			t.Errorf("request %d tells %d times of the changed definition, want %d", i+1, got, want)
		}
	}
	if got := toolResultText(requests[1], "c1"); got != `ran:{"id":1}` {
		t.Errorf("the call answered %q", got)
	}
}

// A compaction closes the notices with the rest, so the next request tells of
// the tools once more: in a Run that compacts, and at the next Run of a Daemon
// that did not see one between two Runs.
func TestACompactionTellsOfTheToolsAgain(t *testing.T) {
	t.Parallel()
	servers := map[string]*fakeServer{"fix": newFakeServer(echoTool{})}
	internal := stubTool{id: contract.ToolWebSearch, body: "found"}
	t.Run("inside a Run", func(t *testing.T) {
		t.Parallel()
		big := strings.Repeat("work line ", 12_000)
		read := func(id models.ToolCallID) testkit.Script {
			return testkit.ToolCalls(models.ToolCall{ID: id, ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"a.txt"}`)})
		}
		model := &scriptedModel{steps: []any{read("r1"), read("r2"), overflowError{}, testkit.Text("## What happened\n- read files"),
			testkit.ToolCalls(through(t, "after", "fix.echo", map[string]any{"text": "still here"})), testkit.Text("done")}}
		r, _ := mcpRig(t, servers, func(cfg *testConfig) {
			cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
			cfg.Tools, cfg.InternalTools = []models.Tool{stubTool{id: contract.ToolRead, body: big}}, []models.Tool{internal}
		})
		s := r.create(t.TempDir())
		r.completes(s.ID, contract.Prompt{Text: "read them"}, 1)
		model.mu.Lock()
		defer model.mu.Unlock()
		first, after, last := model.requests[0], model.requests[4], model.requests[5]
		if !bytes.Equal(marshalTools(t, first.Tools), marshalTools(t, after.Tools)) {
			t.Error("the compaction changed the tools of the request")
		}
		for _, tool := range []string{"fix.echo", contract.ToolWebSearch} {
			if offertest.Told(after)[tool] != offertest.Told(first)[tool] || offertest.Notices(after, `"name":"`+tool+`"`) != 1 {
				t.Errorf("after the compaction the model is told %d times of %s, want once and as before", offertest.Notices(after, tool), tool)
			}
		}
		if got := toolResultText(last, "after"); got != "echo: still here" {
			t.Errorf("the call after the compaction answered %q", got)
		}
	})
	t.Run("between Runs", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
		on := func(c *testConfig) {
			withModel(model)(c)
			c.DataDir = dir
		}
		here, _ := mcpRig(t, servers, on)
		s := here.create(t.TempDir())
		here.completes(s.ID, contract.Prompt{Text: "first"}, 1)
		here.completes(s.ID, contract.Prompt{Text: "second"}, 2)
		var compacted struct{ Replaced bool }
		if status := here.do(http.MethodPost, path(contract.RuntimeRouteCompact, s.ID), nil, &compacted); status != http.StatusOK || !compacted.Replaced {
			t.Fatalf("compact = %d, %+v", status, compacted)
		}
		there, _ := mcpRig(t, servers, on)
		there.completes(s.ID, contract.Prompt{Text: "third"}, 3)
		there.completes(s.ID, contract.Prompt{Text: "fourth"}, 4)
		if sent := lastOfAll(model); offertest.Notices(sent, `"name":"fix.echo"`) != 1 {
			t.Errorf("two Runs after the compaction tell %d times of the tool, want once", offertest.Notices(sent, `"name":"fix.echo"`))
		}
	})
}

// What a model was told of is read from the conversation it goes on with, so a
// fork, a point gone back to and another Daemon each tell what is missing there
// and nothing twice.
func TestTheToolsFollowTheConversation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model := testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("done"), nil })
	on := func(c *testConfig) {
		withModel(model)(c)
		c.DataDir = dir
	}
	expect := func(what string, notices int, want ...string) {
		t.Helper()
		sent := lastOfAll(model)
		// Only the notices of servers count here: each of them names an echo tool.
		if got := offertest.OfServers(sent); !slices.Equal(got, want) || offertest.Notices(sent, ".echo") != notices {
			t.Errorf("%s: %d notices tell of %q, want %d and %q", what, offertest.Notices(sent, ".echo"), got, notices, want)
		}
	}
	old, added, other := newFakeServer(echoTool{}), newFakeServer(echoTool{}), newFakeServer(echoTool{})
	r, provider := mcpRig(t, map[string]*fakeServer{"old": old}, on)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "first"}, 1)
	expect("the first Run", 1, "old.echo")
	provider.edit(map[string]*fakeServer{"old": old, "new": added})
	r.completes(s.ID, contract.Prompt{Text: "second"}, 2)
	expect("a server added", 2, "new.echo", "old.echo")
	r.completes(s.ID, contract.Prompt{Text: "third", Before: r.messageID(s.ID, "second")}, 3)
	expect("back to before it was told of", 2, "new.echo", "old.echo")
	fork := r.fork(s.ID, "")
	r.completes(fork.ID, contract.Prompt{Text: "fourth"}, 4)
	expect("a fork", 2, "new.echo", "old.echo")
	r.completes(r.fork(s.ID, "first").ID, contract.Prompt{Text: "again"}, 1)
	expect("a fork of nothing", 1, "new.echo", "old.echo")

	next, _ := mcpRig(t, map[string]*fakeServer{"other": other}, on)
	next.completes(s.ID, contract.Prompt{Text: "fifth"}, 4)
	expect("another Daemon with another server", 3, "other.echo")
	next.completes(s.ID, contract.Prompt{Text: "anew", Before: next.messageID(s.ID, "first")}, 5)
	expect("back to the first message", 1, "other.echo")
}

// A tool Gotato has inside is told of by its definition with the words that
// made models use it, runs through call, and is in no tool list.
func TestAnInternalToolRunsThroughCall(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.ToolCalls(through(t, "c1", contract.ToolWebSearch, map[string]any{"query": "gotato"})), testkit.Text("done"))
	r := newRig(t, nil, func(c *testConfig) {
		withModel(model)(c)
		c.InternalTools = []models.Tool{stubTool{id: contract.ToolWebSearch, body: "one page"}}
	})
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "look it up"}, 1)
	requests := model.Requests()
	if hasTool(requests[0].Tools, contract.ToolWebSearch) || !hasTool(requests[0].Tools, models.PickToolName) || !hasTool(requests[0].Tools, models.CallToolName) {
		t.Errorf("the request declares %+v, want pick and call and not web_search", requests[0].Tools)
	}
	if offertest.Notices(requests[0], `call {"name": "web_search"`) != 1 || offertest.Told(requests[0])[contract.ToolWebSearch] == "" {
		t.Errorf("the first request does not tell of web_search: %v", offertest.Told(requests[0]))
	}
	if got := toolResultText(requests[1], "c1"); got != "one page" {
		t.Errorf("the call answered %q", got)
	}
	started := 0
	for _, event := range r.storedOf(s.ID) {
		if e, ok := event.(core.ToolStarted); ok && e.ToolID == contract.ToolWebSearch {
			started++
		}
	}
	if started != 1 {
		t.Errorf("the Record holds %d calls of web_search under its own name, want 1", started)
	}
}

// Servers with few tools are told of by definition and those past the room by
// a line, and neither changes its form while the conversation goes.
func TestExternalOffersKeepTheirForm(t *testing.T) {
	t.Parallel()
	server := func(name string, tools, bytes int) ToolServer {
		out := ToolServer{Name: name, Description: "About " + name + ".\nMore."}
		for i := range tools {
			id := fmt.Sprintf("%s.t%02d", name, i)
			out.Tools = append(out.Tools, stubTool{id: id, body: "", about: strings.Repeat("x", bytes)})
		}
		return out
	}
	small, large := server("small", 2, 100), server("large", 40, externalOfferBytes/40)
	forms := func(told map[string]string, servers ...ToolServer) string {
		var out []string
		for _, offer := range externalOffers(servers, told) {
			if strings.HasSuffix(offer.Name, ".t00") || strings.HasSuffix(offer.Name, ".*") {
				out = append(out, offer.Name)
			}
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct {
		name    string
		told    map[string]string
		servers []ToolServer
		want    string
	}{
		{"both fit in no order", nil, []ToolServer{large, small}, "large.* small.t00"},
		{"told of by definition", map[string]string{"large.t00": "{}"}, []ToolServer{large, small}, "large.t00 small.*"},
		{"told of by a line", map[string]string{"small.*": "- small"}, []ToolServer{small}, "small.*"},
		{"no tool", nil, []ToolServer{{Name: "empty"}}, ""},
	} {
		if got := forms(tc.told, tc.servers...); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if line := groupOffer(large).Line; line != `- large has 40 tools: pick "large" lists them, and pick with words of what you need finds one. About large.` {
		t.Errorf("the line of a large server is %q", line)
	}
}

// Servers turned on one at a time take the room of the definitions once,
// whichever name comes first.
func TestServersThatComeLaterShareTheRoom(t *testing.T) {
	t.Parallel()
	for _, order := range [][]string{{"a", "b", "c", "d"}, {"d", "c", "b", "a"}} {
		var servers []ToolServer
		told := map[string]string{}
		for _, name := range order {
			tool := stubTool{id: name + ".t", about: strings.Repeat("x", externalOfferBytes*2/3)}
			servers = append(servers, ToolServer{Name: name, Tools: []models.Tool{tool}})
			slices.SortFunc(servers, func(a, b ToolServer) int { return strings.Compare(a.Name, b.Name) })
			for _, offer := range externalOffers(servers, told) {
				told[offer.Name] = offer.Line
			}
		}
		size := 0
		for _, line := range told {
			size += len(line)
		}
		if size > externalOfferBytes || len(told) != len(order) {
			t.Errorf("turned on in the order %v, %d servers take %d bytes, want %d in %d", order, len(told), size, len(order), externalOfferBytes)
		}
	}
}
