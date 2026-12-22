package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The letter of a closed Segment names what there is, and there is none when
// nothing changed.
func TestTheLetterOfAClosedSegmentNamesWhatWentOutOfSight(t *testing.T) {
	t.Parallel()
	if letter, ok := postoffice.SegmentClosed("s1", 3, timeline.Ledger{}, nil); ok {
		t.Errorf("a Segment with nothing to say got %+v", letter)
	}
	ledger := timeline.Ledger{Changed: []timeline.FileChange{{Path: "a.go"}}, Skills: []string{"deploy"}}
	letter, ok := postoffice.SegmentClosed("s1", 3, ledger, []contract.TaskInfo{{ID: "t1", Command: "npm run dev", Log: "/tmp/t1.log"}})
	if !ok || letter.Kind != postoffice.NoticeSegmentClosed {
		t.Fatalf("letter = %+v, %v", letter, ok)
	}
	for _, want := range []string{"Segment 3 closed.", "Files changed in it.", "not shown any more: deploy.", "t1 (npm run dev), output in /tmp/t1.log."} {
		if !strings.Contains(letter.Text, want) {
			t.Errorf("the letter lacks %q: %s", want, letter.Text)
		}
	}
}

// A Segment that closes with no Run going waits for the next Run, once; a
// merged one has no letter.
func TestASegmentClosedBetweenRunsWaitsForTheNext(t *testing.T) {
	t.Parallel()
	h := &Harness{ledger: newRunLedger()}
	source := core.SegmentSource{FromNumber: 1, ToNumber: 9}
	h.noteClosed("s1", core.Segment{Number: 1, Source: source})
	h.noteClosed("s1", core.Segment{Number: 2, Source: source, Merged: []core.MergedSegment{{Number: 1}}})
	if kept := h.ledger.takeClosed("s1"); len(kept) != 1 || kept[0].Number != 1 {
		t.Fatalf("kept = %+v, want Segment 1", kept)
	}
	if again := h.ledger.takeClosed("s1"); len(again) != 0 {
		t.Fatalf("kept %+v after they were taken", again)
	}
}

func TestWithinIsRelativeInsideTheWorkspace(t *testing.T) {
	t.Parallel()
	ws := filepath.FromSlash("/w")
	for path, want := range map[string]string{"/w/a/b.go": "a/b.go", "/other/c.go": "/other/c.go", "/w/..d": "..d"} {
		if got := within(ws, filepath.FromSlash(path)); got != filepath.FromSlash(want) {
			t.Errorf("within(%q) = %q, want %q", path, got, want)
		}
	}
	if got := within("", "/w/a"); got != "/w/a" {
		t.Errorf("with no Workspace = %q", got)
	}
}

type overflowRefusal struct{}

func (overflowRefusal) Error() string         { return "HTTP 400: too long" }
func (overflowRefusal) Public() string        { return "HTTP 400: too long" }
func (overflowRefusal) ContextOverflow() bool { return true }

type scriptedModel struct {
	mu       sync.Mutex
	steps    []any
	requests []models.ModelRequest
}

func (m *scriptedModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(12_000)}}
}

func (m *scriptedModel) Stream(ctx context.Context, req models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	m.requests = append(m.requests, req)
	idx := len(m.requests) - 1
	var step any
	if idx < len(m.steps) {
		step = m.steps[idx]
	}
	m.mu.Unlock()
	if err, ok := step.(error); ok {
		return nil, err
	}
	if step, ok := step.(interleaved); ok {
		step.do()
		return testkit.NewFakeModel(step.script).Stream(ctx, req)
	}
	if script, ok := step.(testkit.Script); ok {
		return testkit.NewFakeModel(script).Stream(ctx, req)
	}
	return testkit.NewFakeModel(testkit.Text("## What happened\n- edited app.py")).Stream(ctx, req)
}

// sent returns the requests the model was sent, in order.
func (m *scriptedModel) sent() []models.ModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.requests)
}

// textOf is the text of every Message of a request.
func textOf(request models.ModelRequest) string {
	var body strings.Builder
	for _, message := range request.Messages {
		body.WriteString(models.TextOf(message))
		body.WriteByte('\n')
	}
	return body.String()
}

type stubTool struct {
	id    string
	body  string
	about string
	meta  map[string]string
}

func (t stubTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: t.id, Description: "stub" + t.about, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (t stubTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	body := t.body
	if body == "" {
		body = "ok"
	}
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: body}},
		Metadata: t.meta,
	}, nil
}

// When compaction closes a Segment during a Run, segment_closed is committed
// synchronously before the very first post-compaction model request is sent.
func TestSegmentClosedNoticeReachesFirstPostCompactionRequest(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	appPath := filepath.Join(ws, "app.py")
	model := &scriptedModel{steps: []any{
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: contract.ToolWrite, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "c2", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		overflowRefusal{},
		testkit.Text("## What happened\n- finished the task"),
		testkit.Text("done"),
		testkit.Text("follow-up ok"),
	}}
	// TailBudget keeps up to 20K tokens by default; give turn 1 and turn 2
	// enough bytes so overflow compaction closes turn 1 (which wrote app.py)
	// into Segment 1 while keeping turn 2 in the tail.
	big := strings.Repeat("data line ", 12_000)
	r := newRig(t, testkit.NewFakeModel(testkit.Text("unused")), func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Tools = []models.Tool{
			stubTool{id: contract.ToolWrite, body: big, meta: map[string]string{contract.MetaPath: appPath, contract.MetaAdded: "5", contract.MetaCreated: "true"}},
			stubTool{id: contract.ToolRead, body: big, meta: map[string]string{contract.MetaPath: appPath}},
		}
	})
	info := r.create(ws)
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "write and read the script"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d (%s)", status, code)
	}
	eventually(t, "run to end", func() bool {
		for _, ev := range r.storedOf(info.ID) {
			if _, ok := ev.(core.RunEnded); ok {
				return true
			}
		}
		return false
	})
	if r.runsEnded(info.ID, core.RunStatusCompleted) != 1 {
		t.Fatalf("run did not complete: %+v", r.storedOf(info.ID))
	}

	model.mu.Lock()
	reqs := append([]models.ModelRequest(nil), model.requests...)
	model.mu.Unlock()
	if len(reqs) != 5 {
		t.Fatalf("model requests = %d, want 5 (turn1, turn2, turn3 overflow, recap, turn3 retry)", len(reqs))
	}
	var body strings.Builder
	for _, msg := range reqs[4].Messages {
		body.WriteString(models.TextOf(msg))
		body.WriteByte('\n')
	}
	for _, want := range []string{`<segment n="1"`, `<system:segment_closed>`, "app.py"} {
		if !strings.Contains(body.String(), want) {
			t.Errorf("first post-compaction request missing %q:\n%s", want, body.String())
		}
	}

	// Neither the user nor the model named the path in retained text.
	// The Segment must carry it once, even when the tool body spilled.
	if strings.Count(body.String(), "app.py") != 1 || !strings.Contains(body.String(), "Files changed in segment 1:\n- app.py") {
		t.Fatalf("missing or repeated change list: %s", body.String())
	}

	// A follow-up Run must not re-commit the already-committed segment_closed notice.
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "follow-up"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d (%s)", status, code)
	}
	eventually(t, "second run to complete", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 2 })
	var queuedNum uint64
	var committed []core.NoticeCommitted
	for _, ev := range r.storedOf(info.ID) {
		switch e := ev.(type) {
		case core.NoticeQueued:
			if e.NoticeKind == postoffice.NoticeSegmentClosed {
				queuedNum = e.Number
			}
		case core.NoticeCommitted:
			if e.Message.Notice != nil && e.Message.Notice.Kind == postoffice.NoticeSegmentClosed {
				committed = append(committed, e)
			}
		}
	}
	if queuedNum == 0 || len(committed) != 1 || committed[0].Queued != queuedNum {
		t.Fatalf("segment_closed queued=%d committed=%+v; want exactly 1 commit referencing queued number", queuedNum, committed)
	}
}

// When compaction closes a Segment over the opening workspace_context notice,
// the closed Segment strips the stale workspace_context body while preserving
// call groups, and the first post-compaction request receives a freshly
// rebased workspace_context notice synchronously.
func TestCompactionRebasesWorkspaceContextAndStripsStaleSnapshot(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	ctxText := "<workspace>\n" + ws + "\n</workspace>\n\n<instructions layer=\"workspace\" path=\"" + filepath.Join(ws, "AGENTS.md") + "\">Follow rule alpha.</instructions>"
	model := &scriptedModel{steps: []any{
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: contract.ToolWrite, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "c2", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		overflowRefusal{},
		testkit.Text("## What happened\n- created app.py"),
		testkit.Text("done"),
		testkit.Text("follow-up ok"),
	}}
	big := strings.Repeat("data line ", 12_000)
	r := newRig(t, testkit.NewFakeModel(testkit.Text("unused")), func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Versions = func(models.SessionID) Versions {
			return Versions{Workspace: "w1", ContextHash: "h1", ContextText: ctxText}
		}
		cfg.Tools = []models.Tool{
			stubTool{id: contract.ToolWrite, body: big, meta: map[string]string{contract.MetaPath: filepath.Join(ws, "app.py")}},
			stubTool{id: contract.ToolRead, body: big, meta: map[string]string{contract.MetaPath: filepath.Join(ws, "app.py")}},
		}
	})
	info := r.create(ws)
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "write and read app.py"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d (%s)", status, code)
	}
	eventually(t, "run to end", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 1 })

	model.mu.Lock()
	reqs := append([]models.ModelRequest(nil), model.requests...)
	model.mu.Unlock()
	if len(reqs) != 5 {
		t.Fatalf("model requests = %d, want 5", len(reqs))
	}
	if !strings.Contains(models.TextOf(reqs[0].Messages[1]), "Follow rule alpha.") {
		t.Fatalf("opening request missing workspace_context: %+v", reqs[0].Messages)
	}
	// Post-compaction request: Segment 1 should not carry the stripped
	// workspace_context text, while the tail carries one freshly rebased copy.
	post := reqs[4]
	if strings.Contains(models.TextOf(post.Messages[0]), "Follow rule alpha.") {
		t.Errorf("closed Segment 1 retained stale workspace_context text:\n%s", models.TextOf(post.Messages[0]))
	}
	rebased := 0
	for _, msg := range post.Messages {
		if msg.Role == models.RoleNotice && strings.Contains(models.TextOf(msg), "<system:workspace_context>") && strings.Contains(models.TextOf(msg), "Follow rule alpha.") {
			rebased++
		}
	}
	if rebased != 1 {
		t.Fatalf("post-compaction request had %d rebased workspace_context notices, want 1", rebased)
	}
	// Follow-up Run sees the rebased workspace_context already in the tail and
	// does not duplicate it.
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "follow-up"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d (%s)", status, code)
	}
	eventually(t, "second run", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 2 })
	model.mu.Lock()
	last := model.requests[len(model.requests)-1]
	model.mu.Unlock()
	wsNotices := 0
	for _, msg := range last.Messages {
		if msg.Role == models.RoleNotice && strings.Contains(models.TextOf(msg), "<system:workspace_context>") {
			wsNotices++
		}
	}
	if wsNotices != 1 {
		t.Fatalf("follow-up request had %d workspace_context notices, want 1", wsNotices)
	}
}

// interleaved is a step of a scriptedModel that does something while the call
// is under way, and then answers with script.
type interleaved struct {
	do     func()
	script testkit.Script
}

// overflowPast refuses a request and names the provider's limit in tokens,
// which is then the budget of the Segments.
type overflowPast int

func (overflowPast) Error() string         { return "HTTP 400: too long" }
func (overflowPast) Public() string        { return "HTTP 400: too long" }
func (overflowPast) ContextOverflow() bool { return true }
func (o overflowPast) ContextLimit() int   { return int(o) }

// lettersOf returns the text of the notices of kind queued after the Event
// numbered after, in order.
func (r *rig) lettersOf(id, kind string, after uint64) []string {
	r.t.Helper()
	var out []string
	for _, event := range r.storedOf(id) {
		if e, ok := event.(core.NoticeQueued); ok && e.NoticeKind == kind && e.Number > after {
			out = append(out, e.Text)
		}
	}
	return out
}

// toldOf returns the numbers of the Segments the Session has a letter of, in
// the order they were told.
func (r *rig) toldOf(id string, after uint64) []string {
	r.t.Helper()
	var out []string
	for _, text := range r.lettersOf(id, postoffice.NoticeSegmentClosed, after) {
		number, _, _ := strings.Cut(strings.TrimPrefix(text, "Segment "), " ")
		out = append(out, number)
	}
	return out
}

// contextOnDisk is the workspace_context text a rig's Versions read, which a
// test changes as a person does who edits a rule.
type contextOnDisk struct{ text atomic.Value }

func (c *contextOnDisk) write(rule string) {
	c.text.Store("<workspace>\n/w\n</workspace>\n\n" + rule)
}

func (c *contextOnDisk) versions(models.SessionID) Versions {
	text, _ := c.text.Load().(string)
	return Versions{Workspace: "w1", ContextHash: text, ContextText: text}
}

// compactingRig is a rig on model whose tools answer with enough bytes that a
// refused third Turn closes the first, and whose write tool changes app.py.
func compactingRig(t *testing.T, model *scriptedModel, disk *contextOnDisk, edits ...func(*testConfig)) *rig {
	t.Helper()
	big := strings.Repeat("data line ", 12_000)
	return newRig(t, testkit.NewFakeModel(testkit.Text("unused")), func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Versions = disk.versions
		cfg.Tools = []models.Tool{
			stubTool{id: contract.ToolWrite, body: big, meta: map[string]string{contract.MetaPath: "/w/app.py"}},
			stubTool{id: contract.ToolRead, body: big, meta: map[string]string{contract.MetaPath: "/w/app.py"}},
		}
		for _, edit := range edits {
			edit(cfg)
		}
	})
}

func toolStep(id string) testkit.Script {
	return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("c" + id), ToolID: id, Arguments: json.RawMessage(`{"path":"app.py"}`)})
}

// segmentTo is a Segment over the Events up to number, in which app.py changed.
func segmentTo(number uint64) core.Segment {
	return core.Segment{Source: core.SegmentSource{FromNumber: 1, ToNumber: number}, Messages: []models.Message{models.UserMessage("closed")}}
}

// What is written between a compaction and the letters that tell of it does
// not hide it: each Segment closed has its letter once, oldest first, a merged
// one has none, and the model gets the workspace context again. With no
// compaction since, a Turn tells nothing, also when a rule changed on disk.
func TestNothingWrittenMeanwhileHidesACompaction(t *testing.T) {
	t.Parallel()
	closes := func(rec *record.Record, to uint64) error {
		_, err := rec.CloseSegment(core.CompactionWhyPastCeiling, segmentTo(to), nil, nil)
		return err
	}
	merges := func(rec *record.Record, count int) error {
		var numbers []int
		var merged core.Segment
		for _, segment := range rec.Segments()[:count] {
			numbers = append(numbers, segment.Number)
			if len(segment.Merged) > 0 {
				merged.Merged = append(merged.Merged, segment.Merged...)
				continue
			}
			merged.Merged = append(merged.Merged, core.MergedSegment{Number: segment.Number, Source: segment.Source})
		}
		merged.Source, merged.Messages = segmentTo(1).Source, segmentTo(1).Messages
		_, err := rec.MergeSegments(core.CompactionWhyPastBudget, merged, numbers, nil, nil)
		return err
	}
	between := map[string]core.Event{
		"nothing":          nil,
		"a queued message": core.MessageQueued{MessageID: "steer-1", Source: core.MessageSourceSteer},
		"a queued notice":  core.NoticeQueued{MessageID: "notice-1", NoticeKind: "other", Source: models.NoticeSourceService, Text: "hello"},
		"a metadata write": core.MetadataChanged{Key: contract.SessionTitle, Value: "a title"},
	}
	// Segments 1 and 2 are closed and told of before each compaction.
	for name, compaction := range map[string]struct {
		run  func(rec *record.Record, to uint64, write func()) error
		told []string
	}{
		"closes one": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			return closes(rec, to)
		}, []string{"3"}},
		"closes two": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			return errors.Join(closes(rec, to), closes(rec, to))
		}, []string{"3", "4"}},
		"closes one and merges the older": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			err := closes(rec, to)
			write()
			return errors.Join(err, merges(rec, 2))
		}, []string{"3"}},
		"closes one and merges it too": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			err := closes(rec, to)
			write()
			return errors.Join(err, merges(rec, 3))
		}, []string{"3"}},
		"merges only": {func(rec *record.Record, _ uint64, write func()) error {
			defer write()
			return merges(rec, 2)
		}, nil},
	} {
		for what, event := range between {
			t.Run(name+" with "+what, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				disk := &contextOnDisk{}
				disk.write("rule alpha")
				r := compactingRig(t, &scriptedModel{steps: []any{toolStep(contract.ToolWrite), testkit.Text("done")}}, disk)
				id := r.create(t.TempDir()).ID
				r.completes(id, contract.Prompt{Text: "write it"}, 1)
				eventually(t, "the admission to go", func() bool { return !r.h.isAdmitted(id) })

				writer, err := store.OpenWriter(ctx, r.h.store.Records, id, r.h.runner.Instance(), store.WithIdle())
				if err != nil {
					t.Fatal(err)
				}
				rec, to := writer.Record(), writer.Record().Head()
				if err := errors.Join(closes(rec, to), closes(rec, to), writer.Flush(ctx)); err != nil {
					t.Fatal(err)
				}
				before := rec.Head()
				if err := r.h.reserve(id); err != nil {
					t.Fatal(err)
				}
				defer r.h.unreserve(id)
				r.h.tellSegment(id, 2)

				if err := compaction.run(rec, to, func() {
					if event == nil {
						return
					}
					if _, err := writer.Write(ctx, []core.Event{event}); err != nil {
						t.Error(err)
					}
				}); err != nil {
					t.Fatal(err)
				}
				prepare := func() core.TurnPrepared {
					prepared, err := segmentNoticePreparer{h: r.h}.PrepareTurn(ctx, core.PendingTurn{SessionID: models.SessionID(id), Transcript: writer})
					if err != nil {
						t.Fatal(err)
					}
					return prepared
				}
				if !prepare().Changed {
					t.Error("the compaction was not seen")
				}
				if got := r.toldOf(id, before); !slices.Equal(got, compaction.told) {
					t.Errorf("told of Segments %q, want %q", got, compaction.told)
				}
				if got := r.lettersOf(id, postoffice.NoticeWorkspaceContext, before); len(got) != 1 || !strings.Contains(got[0], "rule alpha") {
					t.Errorf("workspace contexts sent = %q, want the one", got)
				}
				disk.write("rule beta")
				stored := len(r.storedOf(id))
				if prepare().Changed || len(r.storedOf(id)) != stored {
					t.Error("a Turn after no compaction told of something")
				}
			})
		}
	}
}

// A person's message that arrives while a compaction merges, after it closed a
// Segment, does not hide that Segment: the first request after the compaction
// tells of it and holds the workspace context, and no later Turn or Run tells
// of it again. A rule that changes on disk in the Run waits for the next one.
func TestASteerDuringAMergeHidesNoClosedSegment(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{contract.MessageSteer, contract.MessageFollowUp} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			var r *rig
			var id string
			disk := &contextOnDisk{}
			disk.write("rule alpha")
			send := func() {
				if status := r.do(http.MethodPost, path(contract.RouteMessages, id), contract.Message{Text: "and be quick", Kind: kind}, nil); status != http.StatusAccepted {
					t.Errorf("the message answered %d", status)
				}
			}
			recap := testkit.Text("## What happened\n- edited app.py")
			model := &scriptedModel{steps: []any{
				toolStep(contract.ToolWrite), testkit.Text("done one"), recap,
				toolStep(contract.ToolWrite), toolStep(contract.ToolRead), overflowPast(10), recap,
				interleaved{send, recap},
				interleaved{func() { disk.write("rule beta") }, testkit.Text("done two")},
				testkit.Text("quickly done"),
				testkit.Text("done three"),
			}}
			r = compactingRig(t, model, disk)
			id = r.create(t.TempDir()).ID
			r.completes(id, contract.Prompt{Text: "first"}, 1)
			if result, err := r.h.runner.Compact(context.Background(), id, compaction.CompactConfig{KeepMessages: 1}); err != nil || !result.Replaced {
				t.Fatalf("compact = %+v, %v", result, err)
			}
			r.completes(id, contract.Prompt{Text: "second"}, 2)

			var closed, queued, merged uint64
			for _, event := range r.storedOf(id) {
				switch e := event.(type) {
				case core.SegmentClosed:
					if e.Segment.Number == 2 {
						closed = e.Number
					} else if len(e.Segment.Merged) > 0 {
						merged = e.Number
					}
				case core.MessageQueued:
					queued = e.Number
				}
			}
			if closed == 0 || closed >= queued || queued >= merged {
				t.Fatalf("Segment 2 closed at %d, the message queued at %d, the merge at %d: want them in this order", closed, queued, merged)
			}
			requests := model.sent()
			if len(requests) != 10 {
				t.Fatalf("model requests = %d, want 10", len(requests))
			}
			for i, request := range requests[8:] {
				text := textOf(request)
				if strings.Count(text, "Segment 2 closed.") != 1 || strings.Contains(text, "Segment 3 closed.") {
					t.Errorf("request %d after the compaction does not tell of Segment 2 alone, once", i)
				}
				if strings.Count(text, "rule alpha") != 1 || strings.Contains(text, "rule beta") {
					t.Errorf("request %d after the compaction does not hold the Run's workspace context once", i)
				}
			}

			r.completes(id, contract.Prompt{Text: "third"}, 3)
			if got := r.toldOf(id, 0); !slices.Equal(got, []string{"1", "2"}) {
				t.Errorf("told of Segments %q, want 1 and 2 once", got)
			}
			if _, admitted := r.h.toldSegment(id); admitted {
				t.Error("the last Segment told of is kept past the Run's admission")
			}
		})
	}
}

// Going back, and another Daemon, tell of no Segment that was told of or left
// behind, and still see the next compaction.
func TestASegmentIsToldOnceAcrossARewindAndARestart(t *testing.T) {
	t.Parallel()
	recap := testkit.Text("## What happened\n- edited app.py")
	compacts := []any{toolStep(contract.ToolWrite), toolStep(contract.ToolRead), overflowRefusal{}, recap, testkit.Text("done")}
	disk, dir := &contextOnDisk{}, t.TempDir()
	disk.write("rule alpha")
	on := func(cfg *testConfig) { cfg.DataDir = dir }
	first := &scriptedModel{steps: slices.Concat(compacts, []any{testkit.Text("ok")}, compacts, compacts)}
	r := compactingRig(t, first, disk, on)
	id := r.create(t.TempDir()).ID
	r.completes(id, contract.Prompt{Text: "one"}, 1)
	r.completes(id, contract.Prompt{Text: "two"}, 2)
	r.completes(id, contract.Prompt{Text: "three"}, 3)
	told := r.toldOf(id, 0)
	if len(told) < 2 {
		t.Fatalf("told of Segments %q, want one of each compaction", told)
	}
	// The part left behind closed Segments, whose numbers no later one takes.
	r.completes(id, contract.Prompt{Text: "other", Before: r.messageID(id, "three")}, 4)
	again := r.toldOf(id, 0)
	if len(again) <= len(told) || !slices.Equal(again[:len(told)], told) || len(slices.Compact(slices.Sorted(slices.Values(again)))) != len(again) {
		t.Errorf("told of Segments %q, then of %q after going back; want new ones, each once", told, again)
	}

	second := &scriptedModel{steps: slices.Concat([]any{testkit.Text("ok")}, compacts)}
	there := compactingRig(t, second, disk, on)
	there.completes(id, contract.Prompt{Text: "four"}, 5)
	if got := there.toldOf(id, 0); !slices.Equal(got, again) {
		t.Errorf("another Daemon told of Segments %q, want no more than %q", got, again)
	}
	there.completes(id, contract.Prompt{Text: "five"}, 6)
	if got := there.toldOf(id, 0); len(got) <= len(again) || slices.Contains(again, got[len(got)-1]) {
		t.Errorf("after another compaction the letters are of %q, want one more than %q", got, again)
	}
}

// The watch reads a Session's Events beside the Run, so it may see that a
// Segment closed only once the Run is over. The next Run does not tell of it
// again.
func TestASegmentTheWatchReadsLateIsToldOnce(t *testing.T) {
	t.Parallel()
	disk := &contextOnDisk{}
	disk.write("rule alpha")
	r := compactingRig(t, &scriptedModel{steps: []any{
		toolStep(contract.ToolWrite), toolStep(contract.ToolRead), overflowRefusal{},
		testkit.Text("## What happened\n- edited app.py"), testkit.Text("done"), testkit.Text("ok"),
	}}, disk)
	id := r.create(t.TempDir()).ID
	r.completes(id, contract.Prompt{Text: "one"}, 1)
	for _, event := range r.storedOf(id) {
		if e, ok := event.(core.SegmentClosed); ok {
			r.h.noteClosed(id, e.Segment)
		}
	}
	r.completes(id, contract.Prompt{Text: "two"}, 2)
	if got := r.toldOf(id, 0); !slices.Equal(got, []string{"1"}) {
		t.Errorf("told of Segments %q, want 1 once", got)
	}
}
