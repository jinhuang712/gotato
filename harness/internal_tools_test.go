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
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// declaresOnly fails unless request declares exactly want, in any order.
func declaresOnly(t *testing.T, what string, request models.ModelRequest, want ...string) {
	t.Helper()
	got := toolNames(request.Tools)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%s declares %q, want %q", what, got, want)
	}
}

// definitionsOf counts the definitions of tool in the messages of a request.
func definitionsOf(request models.ModelRequest, tool string) int {
	count := 0
	for _, m := range request.Messages {
		count += strings.Count(models.TextOf(m), `{"name":"`+tool+`",`)
	}
	return count
}

// subagentTools are the tools that a Session without subagents has none of.
var subagentTools = []string{contract.ToolSpawn, contract.ToolSend, contract.ToolPeek, contract.ToolControl}

// spawn, send, peek and control run through call under their own names. No request
// declares them: a parent and the child it spawns are told of all four by the
// same notice, and open with the same tools and instruction, byte for byte.
func TestSpawnAndSendRunThroughCall(t *testing.T) {
	t.Parallel()
	var child atomic.Value
	r, model := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user, asked := lastUserText(req), !lastIsToolResult(req)
		switch {
		case asked && strings.Contains(user, "hand it over"):
			// A reply in a required format comes back as the child wrote it.
			return testkit.ToolCalls(through(t, "sp1", contract.ToolSpawn, contract.SpawnArgs{Prompt: "child-work", Output: "one line"})), nil
		case asked && strings.Contains(user, "tell it more"):
			return testkit.ToolCalls(through(t, "sd1", contract.ToolSend, contract.SendArgs{To: child.Load().(string), Message: "more-work"})), nil
		case asked && strings.Contains(user, "look at it"):
			return testkit.ToolCalls(through(t, "pk1", contract.ToolPeek, contract.PeekArgs{SessionID: child.Load().(string)})), nil
		case asked && strings.Contains(user, "let it go"):
			return testkit.ToolCalls(through(t, "ct1", contract.ToolControl, contract.ControlArgs{SessionID: child.Load().(string), Action: contract.ControlDetach})), nil
		case strings.Contains(user, "child-work"):
			return testkit.Text("child done"), nil
		}
		return testkit.Text("ok"), nil
	}, nil)
	parent := r.create(t.TempDir())
	r.completes(parent.ID, contract.Prompt{Text: "hand it over"}, 1)
	spawned, answer := r.findToolResult(parent.ID, "sp1")
	if spawned == nil || spawned.Status != models.ToolResultStatusOK || answer != "child done" {
		t.Fatalf("spawn through call = %+v, %q, want the child's reply", spawned, answer)
	}
	childID := spawned.Metadata[contract.MetaSessionID]
	child.Store(childID)
	r.completes(parent.ID, contract.Prompt{Text: "tell it more"}, 2)
	delivered, text := r.findToolResult(parent.ID, "sd1")
	if delivered == nil || delivered.Status != models.ToolResultStatusOK || delivered.Metadata[contract.MetaTarget] != childID {
		t.Fatalf("send through call = %+v, %q, want it delivered to %s", delivered, text, childID)
	}
	testkit.Eventually(t, "the child to answer the message", func() bool { return r.runsEnded(childID, core.RunStatusCompleted) == 2 })
	r.peeksAt(parent.ID, childID)
	r.detaches(parent.ID, childID)

	var started []string
	for _, event := range r.storedOf(parent.ID) {
		if e, ok := event.(core.ToolStarted); ok {
			started = append(started, e.ToolID)
		}
	}
	if want := subagentTools; !slices.Equal(started, want) {
		t.Errorf("the Record holds calls of %q, want %q under their own names", started, want)
	}

	ofParent := r.opensAlike(parent.ID, model.Requests())
	if len(ofParent) != 8 {
		t.Fatalf("the parent sent %d requests, want 8", len(ofParent))
	}
	for i, next := range ofParent[1:] {
		checkGrows(t, fmt.Sprintf("request %d of the parent", i+2), ofParent[i], next)
	}
}

// peeksAt has the parent look at its child, which has answered twice, through
// call, and starts nothing in the child.
func (r *rig) peeksAt(parent, child string) {
	r.t.Helper()
	r.completes(parent, contract.Prompt{Text: "look at it"}, 3)
	seen, text := r.findToolResult(parent, "pk1")
	if seen == nil || seen.Status != models.ToolResultStatusOK || !seen.Executed {
		r.t.Fatalf("peek through call = %+v, %q, want a page", seen, text)
	}
	var page contract.PeekPage
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		r.t.Fatalf("peek answered no JSON: %v\n%s", err, text)
	}
	var replies []string
	for _, entry := range page.Entries {
		if entry.Role == contract.PeekRoleAssistant {
			replies = append(replies, entry.Text)
		}
	}
	if page.SessionID != child || !slices.Equal(replies, []string{"child done", "ok"}) {
		r.t.Errorf("peek shows the replies %q of %s, want both of the child %s", replies, page.SessionID, child)
	}
	if got := r.runsEnded(child, core.RunStatusCompleted); got != 2 || r.h.isRunning(child) {
		r.t.Errorf("after the peek the child had %d Runs, want the 2 it had", got)
	}
}

// detaches has the parent let its child go with control, through call.
func (r *rig) detaches(parent, child string) {
	r.t.Helper()
	r.completes(parent, contract.Prompt{Text: "let it go"}, 4)
	freed, text := r.findToolResult(parent, "ct1")
	if freed == nil || freed.Status != models.ToolResultStatusOK || !freed.Executed || freed.Metadata[contract.MetaTarget] != child {
		r.t.Fatalf("control through call = %+v, %q, want it done to %s", freed, text, child)
	}
	if mode := r.session(child).SpawnMode; mode != contract.SpawnModeDetach {
		r.t.Errorf("the child is in mode %q after control detached it", mode)
	}
}

// opensAlike fails unless every request declares call and pick alone, opens as
// the first does and defines the subagent tools once, and returns those of the
// parent.
func (r *rig) opensAlike(parent string, requests []models.ModelRequest) (ofParent []models.ModelRequest) {
	t := r.t
	t.Helper()
	for i, request := range requests {
		what := fmt.Sprintf("request %d", i+1)
		declaresOnly(t, what, request, models.CallToolName, models.PickToolName)
		if !bytes.Equal(marshalTools(t, request.Tools), marshalTools(t, requests[0].Tools)) || request.SystemInstructions != requests[0].SystemInstructions {
			t.Errorf("%s opens with other tools or another instruction than the first", what)
		}
		if got := slices.Sorted(maps.Keys(offertest.Told(request))); !slices.Equal(got, slices.Sorted(slices.Values(subagentTools))) {
			t.Errorf("%s is told of the tools %q, want %q", what, got, subagentTools)
		}
		tools, err := r.h.subagentTools(models.SessionID(parent))
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools {
			spec := tool.Spec()
			if offertest.Told(request)[spec.ID] != core.ToolDefinition(spec) || definitionsOf(request, spec.ID) != 1 {
				t.Errorf("%s defines %s %d times, as %q", what, spec.ID, definitionsOf(request, spec.ID), offertest.Told(request)[spec.ID])
			}
		}
		if strings.Contains(testkit.UserText(request), "hand it over") {
			ofParent = append(ofParent, request)
		}
	}
	return ofParent
}

// A send with mode wait that runs through call has the reply for its result, and
// the reply, through call as well, names the wait it is for.
func TestAWaitingSendRunsThroughCall(t *testing.T) {
	t.Parallel()
	var child atomic.Value
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		if lastIsToolResult(req) {
			return testkit.Text("ok"), nil
		}
		if envelope, framed := contract.ParseAgentEnvelope(user); framed {
			return testkit.ToolCalls(through(t, "reply", contract.ToolSend, contract.SendArgs{To: envelope.From, ReplyTo: envelope.ReplyTo, Message: "port 8080"})), nil
		}
		switch {
		case strings.Contains(user, "hand it over"):
			return testkit.ToolCalls(through(t, "sp1", contract.ToolSpawn, contract.SpawnArgs{Prompt: "child-work"})), nil
		case strings.Contains(user, "ask it"):
			return testkit.ToolCalls(through(t, "ask", contract.ToolSend, contract.SendArgs{To: child.Load().(string), Message: "which port?", Mode: contract.SendModeWait})), nil
		}
		return testkit.Text("ok"), nil
	}, nil)
	parent := r.create(t.TempDir())
	r.completes(parent.ID, contract.Prompt{Text: "hand it over"}, 1)
	spawned, answer := r.findToolResult(parent.ID, "sp1")
	if spawned == nil || spawned.Status != models.ToolResultStatusOK {
		t.Fatalf("spawn through call = %+v, %q", spawned, answer)
	}
	childID := spawned.Metadata[contract.MetaSessionID]
	child.Store(childID)
	r.completes(parent.ID, contract.Prompt{Text: "ask it"}, 2)
	if asked, text := r.findToolResult(parent.ID, "ask"); asked == nil || asked.Status != models.ToolResultStatusOK || text != "port 8080" || asked.Metadata[contract.MetaTarget] != childID {
		t.Errorf("the waiting send = %+v, %q, want the reply of %s itself", asked, text, childID)
	}
	testkit.Eventually(t, "the child to end", func() bool { return r.runsEnded(childID, core.RunStatusCompleted) == 2 })
	if reply, text := r.findToolResult(childID, "reply"); reply == nil || reply.Status != models.ToolResultStatusOK || reply.Metadata[contract.MetaTarget] != parent.ID {
		t.Errorf("the reply = %+v, %q, want it returned to %s", reply, text, parent.ID)
	}
}

// pick finds spawn, send, peek and control by name and by what they do, and answers with
// the definitions the notice gave.
func TestPickFindsSpawnAndSend(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.ToolCalls(
		mcpCall(t, "named", models.PickToolName, map[string]string{"query": strings.Join(subagentTools, " ")}),
		mcpCall(t, "described", models.PickToolName, map[string]string{"query": "start another session"}),
		mcpCall(t, "peek", models.PickToolName, map[string]string{"query": "peek"}),
		mcpCall(t, "read", models.PickToolName, map[string]string{"query": readPeerQuery}),
		mcpCall(t, "control", models.PickToolName, map[string]string{"query": "pause or terminate a helper"}),
	), testkit.Text("done"))
	r := newRig(t, model, nil)
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "who can help?"}, 1)
	last, _ := model.LastRequest()
	offered := offertest.Told(last)
	for _, tool := range subagentTools {
		if offered[tool] == "" {
			t.Fatalf("the notice does not define %s", tool)
		}
	}
	four := []string{offered[contract.ToolSpawn], offered[contract.ToolSend], offered[contract.ToolPeek], offered[contract.ToolControl]}
	if got, want := toolResultText(last, "named"), strings.Join(four, "\n"); got != want {
		t.Errorf("pick of the four names =\n%s\nwant\n%s", got, want)
	}
	if got := toolResultText(last, "peek"); got != offered[contract.ToolPeek] {
		t.Errorf("pick of peek =\n%s\nwant its definition alone", got)
	}
	if got := toolResultText(last, "read"); !strings.HasPrefix(got, offered[contract.ToolPeek]) {
		t.Errorf("pick of what peek does =\n%s\nwant its definition first", got)
	}
	if got := toolResultText(last, "control"); !strings.HasPrefix(got, offered[contract.ToolControl]) {
		t.Errorf("pick of what control does =\n%s\nwant its definition first", got)
	}
	if got := toolResultText(last, "described"); !strings.Contains(got, offered[contract.ToolSpawn]) {
		t.Errorf("pick of what spawn does =\n%s\nwant its definition", got)
	}
}

// readPeerQuery asks pick for what peek does, in other words than its name.
const readPeerQuery = "read what another session has said"

// A Session with subagents disabled, whether new, a fork of one that had them or
// a fork of one that had not, has none of the four tools to find or to run, by
// call or by name. It declares the same tools as any other, and only the fork
// that was told of them is told they went.
func TestASessionWithoutSubagentsReachesNeitherTool(t *testing.T) {
	t.Parallel()
	const attempt = "try it "
	var peer atomic.Value
	r, model := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		_, mark, trying := strings.Cut(lastUserText(req), attempt)
		if lastIsToolResult(req) || !trying {
			return testkit.Text("ok"), nil
		}
		id := func(name string) models.ToolCallID { return models.ToolCallID(name + "-" + mark) }
		spawn := contract.SpawnArgs{Prompt: "nope"}
		send := contract.SendArgs{To: peer.Load().(string), Message: "nope"}
		peek := contract.PeekArgs{SessionID: peer.Load().(string)}
		control := contract.ControlArgs{SessionID: peer.Load().(string), Action: contract.ControlDetach}
		return testkit.ToolCalls(
			mcpCall(t, id("find"), models.PickToolName, map[string]string{"query": strings.Join(subagentTools, " ")}),
			mcpCall(t, id("find-peek"), models.PickToolName, map[string]string{"query": "peek"}),
			mcpCall(t, id("find-control"), models.PickToolName, map[string]string{"query": "control"}),
			mcpCall(t, id("find-read"), models.PickToolName, map[string]string{"query": readPeerQuery}),
			through(t, id("call-spawn"), contract.ToolSpawn, spawn),
			through(t, id("call-send"), contract.ToolSend, send),
			through(t, id("call-peek"), contract.ToolPeek, peek),
			through(t, id("call-control"), contract.ToolControl, control),
			mcpCall(t, id("name-spawn"), contract.ToolSpawn, spawn),
			mcpCall(t, id("name-send"), contract.ToolSend, send),
			mcpCall(t, id("name-peek"), contract.ToolPeek, peek),
			mcpCall(t, id("name-control"), contract.ToolControl, control),
		), nil
	}, nil)
	enabled := r.create(t.TempDir())
	peer.Store(enabled.ID)
	var has []string
	tools, err := r.h.subagentTools(models.SessionID(enabled.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		has = append(has, tool.Spec().ID)
	}
	if !slices.Equal(has, subagentTools) {
		t.Fatalf("a Session with subagents has the tools %q, want %q", has, subagentTools)
	}
	r.completes(enabled.ID, contract.Prompt{Text: "hello"}, 1)
	with := lastOfAll(model)

	const went = "no longer: control, peek, send, spawn"
	reachesNone := func(name, id, mark string, runs, gone int) {
		t.Helper()
		if got, err := r.h.subagentTools(models.SessionID(id)); got != nil || err != nil {
			t.Errorf("%s has %d subagent tools, %v, want none", name, len(got), err)
		}
		r.completes(id, contract.Prompt{Text: attempt + mark}, runs)
		last := lastOfAll(model)
		if !bytes.Equal(marshalTools(t, last.Tools), marshalTools(t, with.Tools)) {
			t.Errorf("%s declares %q, want the same tools as a Session with subagents", name, toolNames(last.Tools))
		}
		if got := offertest.Told(last); len(got) != 0 || offertest.Notices(last, went) != gone {
			t.Errorf("%s is told of %v and %d times that they went, want nothing and %d", name, got, offertest.Notices(last, went), gone)
		}
		for call, query := range map[string]string{"find-": strings.Join(subagentTools, " "), "find-peek-": "peek", "find-control-": "control"} {
			if got := toolResultText(last, models.ToolCallID(call+mark)); got != "Nothing matches: "+query+"." {
				t.Errorf("%s: pick of %q = %q, want nothing", name, query, got)
			}
		}
		// The words match the tools that read back what left the Context, which every Session has.
		found := toolResultText(last, models.ToolCallID("find-read-"+mark))
		if !strings.Contains(found, `{"name":"read_segment",`) {
			t.Errorf("%s: pick of %q = %q, want the tools a Session has", name, readPeerQuery, found)
		}
		for _, tool := range subagentTools {
			if strings.Contains(found, `{"name":"`+tool+`",`) || strings.Contains(found, "\n"+tool+" — ") {
				t.Errorf("%s: pick of %q finds %s:\n%s", name, readPeerQuery, tool, found)
			}
			for _, route := range []string{"call-", "name-"} {
				call := models.ToolCallID(route + tool + "-" + mark)
				if result, text := r.findToolResult(id, call); result == nil || result.Status == models.ToolResultStatusOK || result.Executed {
					t.Errorf("%s: %s = %+v, %q, want a failure that ran nothing", name, call, result, text)
				}
			}
		}
	}
	var fresh, forked contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: t.TempDir(), NoSubagents: true}, &fresh); status != http.StatusCreated {
		t.Fatalf("create = %d", status)
	}
	if status := r.do(http.MethodPost, path(contract.RouteFork, enabled.ID), contract.Fork{NoSubagents: true}, &forked); status != http.StatusCreated {
		t.Fatalf("fork = %d", status)
	}
	reachesNone("a new Session", fresh.ID, "fresh", 1, 0)
	reachesNone("a fork of one that had them", forked.ID, "forked", 2, 1)
	reachesNone("a fork of one that had not", r.fork(fresh.ID, "").ID, "again", 2, 0)
	if got := len(r.listAll().Sessions); got != 4 {
		t.Errorf("there are %d Sessions, want the 4 the person made", got)
	}
}

// A compaction closes the notice that defined spawn, send, peek and control. The next
// request defines each once more, nowhere twice, and call still runs them.
func TestACompactionDefinesSpawnAndSendOnce(t *testing.T) {
	t.Parallel()
	read := func(id models.ToolCallID) testkit.Script {
		return testkit.ToolCalls(mcpCall(t, id, contract.ToolRead, map[string]string{"path": "a.txt"}))
	}
	model := &scriptedModel{steps: []any{
		read("r1"), read("r2"), overflowError{}, testkit.Text("## What happened\n- read files"),
		testkit.ToolCalls(through(t, "after", contract.ToolSpawn, contract.SpawnArgs{Prompt: "go on from here", Output: "one line"})),
		testkit.Text("child done"), testkit.Text("done"),
	}}
	r := newRig(t, nil, func(cfg *testConfig) {
		withModel(model)(cfg)
		cfg.Tools = []models.Tool{stubTool{id: contract.ToolRead, body: strings.Repeat("work line ", 12_000)}}
	})
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "read them"}, 1)
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.requests) != 7 {
		t.Fatalf("the model was sent %d requests, want 7", len(model.requests))
	}
	first, last := model.requests[0], model.requests[6]
	for i, what := range map[int]string{4: "the request after the compaction", 5: "the child", 6: "the last request"} {
		request := model.requests[i]
		if !bytes.Equal(marshalTools(t, request.Tools), marshalTools(t, first.Tools)) {
			t.Errorf("%s declares %q, want the tools of the first request", what, toolNames(request.Tools))
		}
		for _, tool := range subagentTools {
			if offertest.Told(first)[tool] == "" || offertest.Told(request)[tool] != offertest.Told(first)[tool] || definitionsOf(request, tool) != 1 {
				t.Errorf("%s defines %s %d times, want once and as before", what, tool, definitionsOf(request, tool))
			}
		}
	}
	if segment := models.TextOf(model.requests[4].Messages[0]); !strings.Contains(segment, `call {"name":"read_segment","parameters":{"segment":1}}`) {
		t.Errorf("the Segment does not show the call that reads it:\n%.600s", segment)
	}
	if got := toolResultText(last, "after"); got != "child done" {
		t.Errorf("spawn after the compaction answered %q", got)
	}
}

// The preview of a result that left the Context shows a call the model can make
// as it is written, and the call reads the original. The tools that read it are
// declared in no request.
func TestAModelReadsACutResultWithTheCallItIsShown(t *testing.T) {
	t.Parallel()
	var rows strings.Builder
	for i := range 20 {
		fmt.Fprintf(&rows, "row-%03d %s\n", i, strings.Repeat("x", 4990))
	}
	r, model := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		switch results := testkit.ToolResults(req); len(results) {
		case 0:
			return testkit.ToolCalls(mcpCall(t, "big", contract.ToolRead, map[string]string{"path": "rows.txt"})), nil
		case 1:
			_, shown, _ := strings.Cut(results[0], models.CallToolName+" {")
			var arguments json.RawMessage
			if err := json.NewDecoder(strings.NewReader("{" + shown)).Decode(&arguments); err != nil {
				t.Errorf("the preview shows no call: %v, in %.300q", err, results[0])
			}
			return testkit.ToolCalls(models.ToolCall{ID: "page", ToolID: models.CallToolName, Arguments: arguments}), nil
		}
		return testkit.Text("done"), nil
	}, func(cfg *testConfig) {
		cfg.Tools = []models.Tool{stubTool{id: contract.ToolRead, body: rows.String()}}
	})
	s := r.create(t.TempDir())
	r.completes(s.ID, contract.Prompt{Text: "read the rows"}, 1)
	requests := model.Requests()
	if len(requests) != 3 {
		t.Fatalf("the model was sent %d requests, want 3", len(requests))
	}
	for i, request := range requests {
		declaresOnly(t, fmt.Sprintf("request %d", i+1), request, models.CallToolName, models.PickToolName, contract.ToolRead)
	}
	if preview := toolResultText(requests[2], "big"); strings.Contains(preview, "row-005 ") {
		t.Fatalf("the preview of %d bytes holds a row past it", len(preview))
	}
	if page := toolResultText(requests[2], "page"); !strings.HasPrefix(page, "Result result:big, ") || !strings.Contains(page, "row-005 ") {
		t.Errorf("the shown call read %.300q, want page 1 of the original", page)
	}
}
