package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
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
	h := &Harness{}
	source := core.SegmentSource{FromNumber: 1, ToNumber: 9}
	h.noteClosed("s1", core.Segment{Number: 1, Source: source})
	h.noteClosed("s1", core.Segment{Number: 2, Source: source, Merged: []core.MergedSegment{{Number: 1}}})
	if kept := h.takeClosed("s1"); len(kept) != 1 || kept[0].Number != 1 {
		t.Fatalf("kept = %+v, want Segment 1", kept)
	}
	if again := h.takeClosed("s1"); len(again) != 0 {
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
	if script, ok := step.(testkit.Script); ok {
		return testkit.NewFakeModel(script).Stream(ctx, req)
	}
	return testkit.NewFakeModel(testkit.Text("## What happened\n- edited app.py")).Stream(ctx, req)
}

type stubTool struct {
	id   string
	body string
	meta map[string]string
}

func (t stubTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: t.id, Description: "stub", InputSchema: json.RawMessage(`{"type":"object"}`)}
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

// The tools of MCP servers are frozen anew between a compaction and the letters
// that tell of it, and the write of them does not hide it.
func TestAMetadataWriteHidesNoCompaction(t *testing.T) {
	t.Parallel()
	closed := core.SegmentClosed{Segment: core.Segment{Number: 1, Source: core.SegmentSource{FromNumber: 1, ToNumber: 4}}}
	segments, compacted := closedThisTurn([]core.Event{core.RunStarted{}, closed, core.CompactionEnded{}, core.MetadataChanged{Key: contract.SessionMCPTools}})
	if !compacted || len(segments) != 1 {
		t.Errorf("closedThisTurn = %d Segments, %v, want the one closed", len(segments), compacted)
	}
}
