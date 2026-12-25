package harness

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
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
	if !ok || letter.Kind != postoffice.LetterSegmentClosed {
		t.Fatalf("letter = %+v, %v", letter, ok)
	}
	for _, want := range []string{"Segment 3 closed.", "Files changed in it.", "not shown any more: deploy.", "t1 (npm run dev), output in /tmp/t1.log."} {
		if !strings.Contains(letter.Text.String(), want) {
			t.Errorf("the letter lacks %q: %s", want, letter.Text)
		}
	}
}

// A Segment that closes with no Run going waits for the next Run, once; a
// merged one has no letter.
func TestASegmentClosedBetweenRunsWaitsForTheNext(t *testing.T) {
	t.Parallel()
	h := &Harness{sessions: newSessionBook()}
	source := core.SegmentSource{FromNumber: 1, ToNumber: 9}
	h.noteClosed("s1", core.Segment{Number: 1, Source: source})
	h.noteClosed("s1", core.Segment{Number: 2, Source: source, Merged: []core.MergedSegment{{Number: 1}}})
	if kept := h.sessions.takeClosed("s1"); len(kept) != 1 || kept[0].Number != 1 {
		t.Fatalf("kept = %+v, want Segment 1", kept)
	}
	if again := h.sessions.takeClosed("s1"); len(again) != 0 {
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

// When compaction closes a Segment during a Run, segment_closed is committed
// synchronously before the very first post-compaction model request is sent.
func TestSegmentClosedNoticeReachesFirstPostCompactionRequest(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	appPath := filepath.Join(ws, "app.py")
	model := &scriptedModel{steps: []any{
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: contract.ToolWrite, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "c2", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		overflowError{},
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
	testkit.Eventually(t, "run to end", func() bool {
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

	reqs := model.sent()
	if len(reqs) != 5 {
		t.Fatalf("model requests = %d, want 5 (turn1, turn2, turn3 overflow, recap, turn3 retry)", len(reqs))
	}
	body := textOf(reqs[4])
	for _, want := range []string{`<segment n="1"`, `<system:segment_closed>`, "app.py"} {
		if !strings.Contains(body, want) {
			t.Errorf("first post-compaction request missing %q:\n%s", want, body)
		}
	}

	// Neither the user nor the model named the path in retained text.
	// The Segment must carry it once, even when the tool body spilled.
	if strings.Count(body, "app.py") != 1 || !strings.Contains(body, "Files changed in segment 1:\n- app.py") {
		t.Fatalf("missing or repeated change list: %s", body)
	}

	// A follow-up Run must not re-commit the already-committed segment_closed notice.
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "follow-up"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d (%s)", status, code)
	}
	testkit.Eventually(t, "second run to complete", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 2 })
	var queuedNum uint64
	var committed []core.NoticeCommitted
	for _, ev := range r.storedOf(info.ID) {
		switch e := ev.(type) {
		case core.NoticeQueued:
			if e.Message.Notice.Kind == postoffice.LetterSegmentClosed {
				queuedNum = e.Number
			}
		case core.NoticeCommitted:
			if e.Message.Notice != nil && e.Message.Notice.Kind == postoffice.LetterSegmentClosed {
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
	ctxText := wording.Join("\n\n", placeText(ws), rules.RenderInstructions(rules.LayerWorkspace, filepath.Join(ws, "AGENTS.md"), "Follow rule alpha."))
	model := &scriptedModel{steps: []any{
		testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: contract.ToolWrite, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		testkit.ToolCalls(models.ToolCall{ID: "c2", ToolID: contract.ToolRead, Arguments: json.RawMessage(`{"path":"app.py"}`)}),
		overflowError{},
		testkit.Text("## What happened\n- created app.py"),
		testkit.Text("done"),
		testkit.Text("follow-up ok"),
	}}
	big := strings.Repeat("data line ", 12_000)
	r := newRig(t, testkit.NewFakeModel(testkit.Text("unused")), func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Registry = holding(func(models.SessionID) *registry.Snapshot {
			return &registry.Snapshot{WorkspaceVersion: "w1", Hash: "h1", WorkspaceContext: ctxText}
		})
		cfg.Tools = []models.Tool{
			stubTool{id: contract.ToolWrite, body: big, meta: map[string]string{contract.MetaPath: filepath.Join(ws, "app.py")}},
			stubTool{id: contract.ToolRead, body: big, meta: map[string]string{contract.MetaPath: filepath.Join(ws, "app.py")}},
		}
	})
	info := r.create(ws)
	if status, code := r.prompt(info.ID, contract.Prompt{Text: "write and read app.py"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d (%s)", status, code)
	}
	testkit.Eventually(t, "run to end", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 1 })

	reqs := model.sent()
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
	testkit.Eventually(t, "second run", func() bool { return r.runsEnded(info.ID, core.RunStatusCompleted) == 2 })
	sent := model.sent()
	last := sent[len(sent)-1]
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

// A Daemon that is killed in the middle of a compaction between two Runs stores
// no end of it. The next one settles the Session as a Client reads it, so no
// Client shows a compaction that nobody makes any more.
func TestACompactionThatAKilledDaemonLeftIsOver(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seed(t, dir, "killed", core.CompactionStarted{Why: core.CompactionWhyOnDemand})
	r := newRig(t, nil, func(c *testConfig) { c.DataDir = dir })
	compacting := func() bool {
		state := timeline.New()
		for _, event := range r.storedOf("killed") {
			state.Apply(event)
		}
		return state.Compacting()
	}
	if !compacting() {
		t.Fatal("the store does not say that the killed Daemon compacted")
	}
	r.do(http.MethodGet, path(contract.RuntimeRouteContext, "killed"), nil, nil)
	if compacting() {
		t.Error("the Session still compacts after another Daemon read it")
	}
}
