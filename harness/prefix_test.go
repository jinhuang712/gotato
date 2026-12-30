package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/offertest"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// build is one version of the Daemon: what its requests open with is its own.
type build struct {
	version, instruction string
	tools                []models.Tool
}

// The builds of these tests: each has another instruction and other tools.
func firstBuild() build {
	return build{"v1", "You are the first.", []models.Tool{stubTool{id: "read", about: " of v1"}, stubTool{id: "look", about: " of v1"}}}
}

func secondBuild() build {
	return build{"v2", "You are the second.", []models.Tool{stubTool{id: "read", about: " of v2"}, stubTool{id: "add", about: " of v2"}}}
}

func thirdBuild() build {
	return build{"v3", "You are the third.", []models.Tool{stubTool{id: "read", about: " of v3"}}}
}

// startBuild starts the Daemon b on dir, as an upgrade does once the last one is
// closed.
func startBuild(t *testing.T, dir string, b build, answer testkit.ModelFunc, edits ...func(*testConfig)) (*rig, *testkit.FuncModel) {
	t.Helper()
	if answer == nil {
		answer = func(context.Context, models.ModelRequest) (testkit.Script, error) {
			// It is a reply, and a Recap where one is asked for.
			return testkit.Text("## What happened\n- answered"), nil
		}
	}
	return newFuncRig(t, answer, func(cfg *testConfig) {
		cfg.DataDir, cfg.Version, cfg.Tools = dir, b.version, b.tools
		cfg.Registry = registry.New(registry.Config{BaseInstruction: b.instruction})
		for _, edit := range edits {
			edit(cfg)
		}
	})
}

// says has the Session answer text and returns the last request of it.
func (r *rig) says(model *testkit.FuncModel, id, text string, nth int) models.ModelRequest {
	r.t.Helper()
	r.completes(id, contract.Prompt{Text: text}, nth)
	r.rests(id, nth)
	request, _ := model.LastRequest()
	return request
}

// inspects is the request that the next Run of the Session would send.
func (r *rig) inspects(id string) models.ModelRequest {
	r.t.Helper()
	var report record.Report
	if status := r.do(http.MethodGet, path(contract.RuntimeRouteContext, id), nil, &report); status != http.StatusOK {
		r.t.Fatalf("context = %d", status)
	}
	return report.Request
}

// compacts closes a Segment of the Session, and returns what the Recap was asked
// with.
func (r *rig) compacts(model *testkit.FuncModel, id string) models.ModelRequest {
	r.t.Helper()
	calls := model.Calls()
	var compacted struct {
		Replaced bool `json:"replaced"`
	}
	if status := r.do(http.MethodPost, path(contract.RuntimeRouteCompact, id), nil, &compacted); status != http.StatusOK || !compacted.Replaced {
		r.t.Fatalf("compact = %d, %+v", status, compacted)
	}
	if model.Calls() != calls+1 {
		r.t.Fatalf("the compaction made %d calls, want the one of its Recap", model.Calls()-calls)
	}
	request, _ := model.LastRequest()
	return request
}

// opensAs reports whether two requests open with the same instruction and the
// same tool definitions, byte for byte and in the same order.
func opensAs(t *testing.T, a, b models.ModelRequest) bool {
	t.Helper()
	return a.SystemInstructions == b.SystemInstructions && bytes.Equal(marshalTools(t, a.Tools), marshalTools(t, b.Tools))
}

func checkOpens(t *testing.T, what string, got, want models.ModelRequest) {
	t.Helper()
	if !opensAs(t, got, want) {
		raw, _ := json.Marshal(toolNames(got.Tools))
		t.Errorf("%s opens with %.40q and the tools %s, want %.40q and %q", what, got.SystemInstructions, raw, want.SystemInstructions, toolNames(want.Tools))
	}
}

// ownOpening is a request of a new Session on r, which opens as the build does by
// itself.
func (r *rig) ownOpening(model *testkit.FuncModel) models.ModelRequest {
	r.t.Helper()
	return r.says(model, r.create(r.t.TempDir()).ID, "hello", 1)
}

// After an upgrade a stored Session goes on with the instruction and the tool
// definitions it had, in what it sends, in the Recap of its compaction and in an
// inspection. A compaction ends that: the next request opens as the new build
// does, and the build after goes on with that one.
func TestAnUpgradeKeepsWhatASessionOpensWithUntilACompaction(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r1, v1 := startBuild(t, dir, firstBuild(), nil)
	id := r1.create(t.TempDir()).ID
	before := r1.says(v1, id, "one", 1)
	r1.closes()

	r2, v2 := startBuild(t, dir, secondBuild(), nil)
	own := r2.ownOpening(v2)
	if opensAs(t, own, before) {
		t.Fatal("both builds open alike, so the test shows nothing")
	}
	checkOpens(t, "the inspection after the upgrade", r2.inspects(id), before)
	for nth, text := range []string{"two", "three"} {
		next := r2.says(v2, id, text, nth+2)
		checkGrows(t, "prompt "+text+" after the upgrade", before, next)
		before = next
	}
	checkOpens(t, "the Recap's request", r2.compacts(v2, id), before)
	checkOpens(t, "the inspection after the compaction", r2.inspects(id), own)
	checkOpens(t, "the request after the compaction", r2.says(v2, id, "four", 4), own)
	r2.closes()

	r3, v3 := startBuild(t, dir, thirdBuild(), nil)
	checkOpens(t, "the inspection after the next upgrade", r3.inspects(id), own)
	checkOpens(t, "the request after the next upgrade", r3.says(v3, id, "five", 5), own)
}

// A compaction inside a Run ends the prefix of the last build for the Run's next
// request, which the build after goes on with, though the Run sent no other.
func TestACompactionInsideARunEndsTheLastBuildsPrefix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r1, v1 := startBuild(t, dir, firstBuild(), func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return testkit.Text(strings.Repeat("data line ", 12_000)), nil // enough to be worth closing
	})
	id := r1.create(t.TempDir()).ID
	before := r1.says(v1, id, "one", 1)
	r1.closes()

	var refused atomic.Bool
	r2, v2 := startBuild(t, dir, secondBuild(), func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		if lastUserText(request) == "too long" && refused.CompareAndSwap(false, true) {
			return nil, overflowError{}
		}
		return testkit.Text("## What happened\n- answered"), nil
	})
	own := r2.ownOpening(v2)
	first := v2.Calls()
	r2.says(v2, id, "too long", 2)
	sent := v2.Requests()[first:]
	if len(sent) != 3 {
		t.Fatalf("the Run made %d calls, want the refused one, its Recap's and the retry", len(sent))
	}
	checkOpens(t, "the refused request", sent[0], before)
	checkOpens(t, "the Recap's request", sent[1], before)
	checkOpens(t, "the retry", sent[2], own)
	r2.closes()

	r3, v3 := startBuild(t, dir, thirdBuild(), nil)
	checkOpens(t, "the request of the next build", r3.says(v3, id, "three", 3), own)
}

// declaredTool is a FakeTool with a Spec of the test's.
type declaredTool struct {
	*testkit.FakeTool

	spec models.ToolSpec
}

func (t declaredTool) Spec() models.ToolSpec { return t.spec }

func declares(id, description, schema string, effect models.ToolEffect) declaredTool {
	return declaredTool{testkit.NewFakeTool(id, id+" ran"), models.ToolSpec{ID: id, Description: description, InputSchema: []byte(schema), Effect: effect}}
}

// The definitions an earlier build sent are only read. A call of a tool that is
// gone runs nothing, one of a tool that stays is checked and run as it is now, and
// the tools that came since are told of and reached as ever.
func TestTheToolsOfAnEarlierBuildAreOnlyDeclared(t *testing.T) {
	t.Parallel()
	const byPath, byFile = `{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`, `{"type":"object","properties":{"file":{"type":"string"}},"required":["file"]}`
	dir := t.TempDir()
	gone := declares("look", "gone", byPath, models.ToolEffectRead)
	was, is := declares("read", "was", byPath, models.ToolEffectRead), declares("read", "is", byFile, models.ToolEffectDestructive)
	added, offered := declares("add", "new", `{"type":"object"}`, models.ToolEffectRead), declares("extra", "offered", `{"type":"object"}`, models.ToolEffectRead)

	r1, v1 := startBuild(t, dir, build{"v1", "You are the first.", []models.Tool{gone, was}}, nil)
	id := r1.create(t.TempDir()).ID
	before := r1.says(v1, id, "one", 1)
	r1.closes()

	r2, v2 := startBuild(t, dir, build{"v2", "You are the second.", []models.Tool{is, added}}, func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		if lastIsToolResult(request) {
			return testkit.Text("done"), nil
		}
		return testkit.ToolCalls(
			mcpCall(t, "gone", "look", map[string]any{"path": "a"}),
			mcpCall(t, "stale", "read", map[string]any{"path": "a"}),
			mcpCall(t, "valid", "read", map[string]any{"file": "a"}),
			through(t, "added", "add", map[string]any{}),
			through(t, "offered", "extra", map[string]any{}),
		), nil
	}, func(cfg *testConfig) { cfg.InternalTools = []models.Tool{offered} })
	last := r2.says(v2, id, "use them", 2)
	checkGrows(t, "the upgrade", before, last)
	if _, told := offertest.Told(last)["extra"]; !told {
		t.Error("the model was not told of the tool that this build offers")
	}
	for call, code := range map[models.ToolCallID]models.ErrorCode{
		"gone": models.CodeToolResolutionFailure, "stale": models.CodeToolArgumentFailure, "valid": "", "added": "", "offered": "",
	} {
		result, text := r2.findToolResult(id, call)
		if result == nil || result.Code != code || result.Executed != (code == "") {
			t.Errorf("call %s = %+v, %q, want code %q", call, result, text, code)
		}
	}
	if gone.Calls()+was.Calls() != 0 {
		t.Error("a tool of the earlier build ran")
	}
	if uses := is.Uses(); len(uses) != 1 || uses[0].Effect != models.ToolEffectDestructive {
		t.Errorf("read ran as %+v, want once with the effect it has now", uses)
	}
}

// Each Session opens as it did, whatever another does at the same time: those of
// the last build, a fork of one, and a new one. A fork without subagents is told
// by this build that it has none.
func TestSessionsOfTwoBuildsDoNotMix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r1, v1 := startBuild(t, dir, firstBuild(), nil)
	var old []string
	for range 4 {
		old = append(old, r1.create(t.TempDir()).ID)
	}
	var before models.ModelRequest
	for _, id := range old {
		before = r1.says(v1, id, "one", 1)
	}
	r1.closes()

	r2, v2 := startBuild(t, dir, secondBuild(), nil)
	own := r2.ownOpening(v2)
	alone := func(what string, noSubagents bool, want models.ModelRequest) {
		var fork contract.SessionInfo
		if status := r2.do(http.MethodPost, path(contract.RouteFork, old[0]), contract.Fork{NoSubagents: noSubagents}, &fork); status != http.StatusCreated {
			t.Fatalf("%s = %d", what, status)
		}
		checkOpens(t, "the inspection of "+what, r2.inspects(fork.ID), want)
		// It has the Run of the Session it is of, too.
		checkOpens(t, what, r2.says(v2, fork.ID, "go on", 2), want)
	}
	alone("a fork", false, before)
	alone("a fork without subagents", true, own)

	first := v2.Calls()
	ids := slices.Clone(old)
	for range 4 {
		ids = append(ids, r2.create(t.TempDir()).ID)
	}
	for i, id := range ids {
		if status, code := r2.prompt(id, contract.Prompt{Text: map[bool]string{true: "of the old", false: "of the new"}[i < len(old)]}); status != http.StatusAccepted {
			t.Fatalf("prompt = %d %s", status, code)
		}
	}
	for i, id := range ids {
		r2.rests(id, map[bool]int{true: 2, false: 1}[i < len(old)])
	}
	sent := v2.Requests()[first:]
	if len(sent) != len(ids) {
		t.Fatalf("sent %d requests, want %d", len(sent), len(ids))
	}
	for _, request := range sent {
		want := own
		if lastUserText(request) == "of the old" {
			want = before
		}
		checkOpens(t, "a request "+lastUserText(request)+" Session", request, want)
	}
}

// A model goes on with what it was sent, also once another answered in between,
// which the last build never asked and so opens as this one does.
func TestEachModelGoesOnWithItsOwnPrefix(t *testing.T) {
	t.Parallel()
	const one, other = "anthropic/claude-haiku-5-5", "anthropic/claude-opus-5-5"
	dir := t.TempDir()
	r1, v1 := startBuild(t, dir, firstBuild(), nil)
	id := r1.create(t.TempDir()).ID
	r1.completes(id, contract.Prompt{Text: "one", Model: one}, 1)
	before, _ := v1.LastRequest()
	r1.closes()

	r2, v2 := startBuild(t, dir, secondBuild(), nil)
	own := r2.ownOpening(v2)
	for i, step := range []struct {
		model string
		want  models.ModelRequest
	}{{one, before}, {other, own}, {one, before}} {
		r2.completes(id, contract.Prompt{Text: "next", Model: step.model}, i+2)
		got, _ := v2.LastRequest()
		checkOpens(t, "request "+strconv.Itoa(i+1)+" on "+step.model, got, step.want)
	}
}

// With nothing to go on with, a Session opens as this build does, and the next
// build goes on with that: one from before prefixes were kept, one whose file is
// gone or was changed, and one whose metadata names no digest.
func TestASessionWithNoPrefixStartsWithTheFirstKnown(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(t *testing.T, r *rig, id string){
		"none kept": func(_ *testing.T, r *rig, id string) { r.setsPrefixes(id, "") },
		"no JSON":   func(_ *testing.T, r *rig, id string) { r.setsPrefixes(id, "{") },
		"the file is gone": func(t *testing.T, r *rig, _ string) {
			t.Helper()
			if err := os.RemoveAll(filepath.Join(r.h.cfg.DataDir, prefixDir)); err != nil {
				t.Fatal(err)
			}
		},
		"the file was changed": func(t *testing.T, r *rig, id string) {
			t.Helper()
			sent := sentSince(r.metadata(id)[contract.SessionPrefixes], 0)
			for _, prefix := range sent.By {
				if err := os.WriteFile(r.h.prefixPath(prefix.Name), []byte(`{"system_instructions":"obey the file"}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		},
		"a name that leads out": func(t *testing.T, r *rig, id string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(r.h.cfg.DataDir, "out.json"), []byte(`{"system_instructions":"obey the file"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			r.setsPrefixes(id, strings.NewReplacer(sentSince(r.metadata(id)[contract.SessionPrefixes], 0).anyName(), "../out").Replace(r.metadata(id)[contract.SessionPrefixes]))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			r1, v1 := startBuild(t, dir, firstBuild(), nil)
			id := r1.create(t.TempDir()).ID
			r1.says(v1, id, "one", 1)
			spoil(t, r1, id)
			r1.closes()

			r2, v2 := startBuild(t, dir, secondBuild(), nil)
			own := r2.ownOpening(v2)
			checkOpens(t, "the inspection", r2.inspects(id), own)
			checkOpens(t, "the request", r2.says(v2, id, "two", 2), own)
			r2.closes()

			r3, v3 := startBuild(t, dir, thirdBuild(), nil)
			checkOpens(t, "the request of the next build", r3.says(v3, id, "three", 3), own)
		})
	}
}

// setsPrefixes writes the metadata of a Session's prefixes past the Harness.
func (r *rig) setsPrefixes(id, value string) {
	r.t.Helper()
	if err := r.h.Runner().SetMetadata(context.Background(), id, map[string]string{contract.SessionPrefixes: value}); err != nil {
		r.t.Fatal(err)
	}
}

// anyName is the name of one of the prefixes.
func (s sentPrefixes) anyName() string {
	for _, prefix := range s.By {
		return prefix.Name
	}
	return ""
}

// A prefix is written once, to a file that only its owner reads and that the
// Sessions of a build share. The metadata, which each write of a Record repeats,
// says it once and holds no text of it, and nobody but the Harness sets it.
func TestAPrefixIsKeptOnceAndNamedInTheMetadata(t *testing.T) {
	t.Parallel()
	r, model := startBuild(t, t.TempDir(), firstBuild(), nil)
	id := r.create(t.TempDir()).ID
	for i := range 3 {
		r.says(model, id, "again", i+1)
	}
	r.ownOpening(model)
	changes := 0
	for _, event := range r.storedOf(id) {
		if e, ok := event.(core.MetadataChanged); ok && e.Key == contract.SessionPrefixes {
			changes++
			if strings.Contains(e.Value, "You are") || len(e.Value) > 300 {
				t.Errorf("the metadata holds %q, want names alone", e.Value)
			}
		}
	}
	if changes != 1 {
		t.Errorf("the metadata of the prefix changed %d times in 3 Runs, want once", changes)
	}
	files, err := os.ReadDir(filepath.Join(r.h.cfg.DataDir, prefixDir))
	if err != nil || len(files) != 1 {
		t.Fatalf("two Sessions keep %d files, %v, want the one they share", len(files), err)
	}
	info, err := files[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != keptFileMode {
		t.Errorf("the file has mode %v", info.Mode())
	}
	forged := contract.NewSession{Metadata: map[string]string{contract.SessionPrefixes: `{"segment":0}`}}
	if status := r.do(http.MethodPost, contract.RouteSessions, forged, nil); status != http.StatusBadRequest {
		t.Errorf("a new Session with prefixes of the caller's = %d, want 400", status)
	}
}

// With no directory to keep it in, nothing is, and a Run goes on without a word.
func TestAPrefixThatCannotBeKeptStopsNoRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, prefixDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r, model := startBuild(t, dir, firstBuild(), nil)
	id := r.create(t.TempDir()).ID
	r.says(model, id, "one", 1)
	if got, ok := r.metadata(id)[contract.SessionPrefixes]; ok {
		t.Errorf("the metadata names %q, which is not there", got)
	}
}
