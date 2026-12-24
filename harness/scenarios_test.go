package harness

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// scenarioRig is a Harness whose models file is stated, with a Session to
// spawn from. Every Run that is told to fail does.
func scenarioRig(t *testing.T, stated string) (r *rig, dir string, spawn func(contract.SpawnArgs) models.ToolResult) {
	t.Helper()
	dir = t.TempDir()
	writeFile(t, dir, contract.ModelsFile, stated)
	r, _ = newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		if strings.Contains(testkit.UserText(req), "please fail") {
			return testkit.Script{}, models.ErrorOf(models.CodeModelFailure, "refused")
		}
		return testkit.Text("done"), nil
	}, func(c *testConfig) { c.GlobalDir = dir })
	parent := r.create(t.TempDir())
	return r, dir, func(args contract.SpawnArgs) models.ToolResult {
		t.Helper()
		if args.Prompt == "" {
			args.Prompt = "x"
		}
		res, err := r.h.runSpawn(t.Context(), models.ToolUse{SessionID: models.SessionID(parent.ID), Arguments: spawnCallJSON(t, args)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
}

func TestAScenarioFillsWhatTheSpawnLeavesOut(t *testing.T) {
	t.Parallel()
	r, dir, spawn := scenarioRig(t, `{"default": {"model": "`+haiku+`", "effort": "medium"}, "scenarios": {
		"code-review": {"context": "fork", "model": "`+sonnet+`", "effort": "high"}, "search": {"effort": "low"}}}`)
	for _, tc := range []struct {
		name string
		args contract.SpawnArgs
		want string
	}{
		{"built in, presets nothing", contract.SpawnArgs{Scenario: "advising"}, haiku + "@medium"},
		{"preset", contract.SpawnArgs{Scenario: "code-review", Context: contract.SpawnContextFresh}, sonnet + "@high"},
		{"preset effort alone", contract.SpawnArgs{Scenario: "search"}, haiku + "@low"},
		{"the call's effort wins", contract.SpawnArgs{Scenario: "code-review", Context: contract.SpawnContextFresh, Effort: "low"}, sonnet + "@low"},
		{"the call's model wins, with the caller's effort", contract.SpawnArgs{Scenario: "code-review", Context: contract.SpawnContextFresh, Model: haiku}, haiku + "@medium"},
	} {
		tc.args.Prompt = "x"
		plan, msg := r.h.validateSpawn(tc.args)
		if msg != "" {
			t.Errorf("%s: %s", tc.name, msg)
			continue
		}
		if req := (spawnLaunch{plan: plan}); r.h.placeSpawn(&req) != "" || req.model+"@"+req.effort != tc.want {
			t.Errorf("%s: runs on %s@%s, want %s", tc.name, req.model, req.effort, tc.want)
		}
	}

	args := contract.SpawnArgs{Prompt: "x", Scenario: "code-review"}
	if plan, msg := r.h.validateSpawn(args); msg != "" || plan.ctxMode != contract.SpawnContextFork {
		t.Errorf("the scenario's context: %+v %q, want fork", plan, msg)
	}

	// The file is read again for each spawn, so an edit counts from the next one.
	writeFile(t, dir, contract.ModelsFile, `{"default": {"model": "`+haiku+`"}, "scenarios": {"search": {"disabled": true}, "translate": {"description": "put a text into another language"}}}`)
	if res := spawn(contract.SpawnArgs{Scenario: "translate"}); res.Status != models.ToolResultStatusOK {
		t.Errorf("an added scenario: %+v", res)
	}
	res := spawn(contract.SpawnArgs{Scenario: "search"})
	if res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, "advising, code-review, investigation, plan-review, reading, translate") {
		t.Errorf("a disabled scenario: %+v, want a refusal that names the others", res)
	}
}

// Nothing falls back in silence: the caller learns which model failed and
// assigns another itself.
func TestAScenarioWhoseModelFailsSaysSo(t *testing.T) {
	t.Parallel()
	_, _, spawn := scenarioRig(t, `{"default": {"model": "`+haiku+`"}, "scenarios": {
		"code-review": {"model": "`+sonnet+`"}, "advising": {"model": "nobody/nothing"}}}`)
	if res := spawn(contract.SpawnArgs{Scenario: "advising"}); res.Status != models.ToolResultStatusFailed ||
		!strings.Contains(res.SafeError, "Nothing was started. Set model to your own, "+haiku) {
		t.Errorf("a model that is not offered: %+v", res)
	}
	const hint = "Set model and effort yourself"
	if res := spawn(contract.SpawnArgs{Prompt: "please fail", Scenario: "code-review"}); res.Status != models.ToolResultStatusFailed ||
		!strings.Contains(res.SafeError, "model call failed") || !strings.Contains(res.SafeError, sonnet) || !strings.Contains(res.SafeError, hint) {
		t.Errorf("a model that does not answer: %+v", res)
	}
	if res := spawn(contract.SpawnArgs{Prompt: "please fail", Model: sonnet}); strings.Contains(res.SafeError, hint) {
		t.Errorf("the caller named the model, so it needs no hint: %+v", res)
	}
}

// A spawn in the background that fails tells the caller as much as one it waits
// for: why, and that the scenario chose the model.
func TestABackgroundSpawnSaysWhyItFailed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, contract.ModelsFile, `{"default": {"model": "`+haiku+`"}, "scenarios": {"code-review": {"model": "`+sonnet+`"}}}`)
	told := make(chan string, 1)
	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		text := testkit.UserText(req)
		if strings.Contains(text, "[spawn_callback") {
			told <- text
			return testkit.Text("ok"), nil
		}
		return testkit.Script{}, models.ErrorOf(models.CodeModelFailure, "refused")
	}, func(c *testConfig) { c.GlobalDir = dir })
	parent := r.create(t.TempDir())
	res, err := r.h.runSpawn(t.Context(), models.ToolUse{SessionID: models.SessionID(parent.ID), Arguments: spawnCallJSON(t, contract.SpawnArgs{
		Prompt: "x", Scenario: "code-review", Mode: contract.SpawnModeNotify,
	})}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		t.Fatalf("the spawn: %+v, %v", res, err)
	}
	select {
	case text := <-told:
		for _, want := range []string{"failed", "model call failed", "It ran on " + sonnet, "Set model and effort yourself"} {
			if !strings.Contains(text, want) {
				t.Errorf("the report omits %q:\n%s", want, text)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the caller was told nothing")
	}
}

// The scenarios enter with the workspace context, a change of them is told at
// the next Run without touching what was sent before, and a Session without
// sub-agents hears nothing of them.
func TestTheModelIsToldOfTheScenarios(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r, fm := newFuncRig(t, func(_ context.Context, _ models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil },
		func(c *testConfig) {
			c.GlobalDir = dir
			c.Registry = holding(func(models.SessionID) *registry.Snapshot {
				return &registry.Snapshot{WorkspaceVersion: "w", WorkspaceSection: "<workspace>\n/w\n</workspace>", WorkspaceContext: "<workspace>\n/w\n</workspace>"}
			})
		})
	runs := map[string]int{}
	told := func(id string) string {
		t.Helper()
		runs[id]++
		r.completes(id, contract.Prompt{Text: "hi"}, runs[id])
		requests := fm.Requests()
		var b strings.Builder
		for _, m := range requests[len(requests)-1].Messages {
			b.WriteString(models.TextOf(m) + "\n")
		}
		return b.String()
	}
	s := r.create(t.TempDir())
	first := told(s.ID)
	if strings.Count(first, "<scenarios>") != 1 || !strings.Contains(first, "- code-review: review a change for mistakes") || !strings.Contains(first, "gotato config scenarios --help") {
		t.Fatalf("the first Run is told:\n%s", first)
	}
	if again := told(s.ID); strings.Count(again, "<scenarios>") != 1 {
		t.Errorf("nothing changed, and the second Run is told again:\n%s", again)
	}
	writeFile(t, dir, contract.ModelsFile, `{"scenarios": {"code-review": {"context": "fork", "model": "`+sonnet+`", "effort": "high"}}}`)
	changed := told(s.ID)
	opening, _, found := strings.Cut(first, "hi")
	if !found {
		t.Fatalf("the first Run is not told the prompt:\n%s", first)
	}
	if !strings.HasPrefix(changed, opening) || !strings.Contains(changed, "- code-review (fork, "+sonnet+", effort high): review a change") {
		t.Errorf("after an edit the Run is told:\n%s", changed)
	}

	var plain contract.SessionInfo
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: t.TempDir(), NoSubagents: true}, &plain); status != http.StatusCreated {
		t.Fatalf("create = %d", status)
	}
	if got := told(plain.ID); strings.Contains(got, "<scenarios>") {
		t.Errorf("a Session without sub-agents is told of scenarios:\n%s", got)
	}
}

// A person changes the scenarios over the route the command calls, and the
// models file keeps what else they wrote.
func TestScenariosAreSetOverTheRoute(t *testing.T) {
	t.Parallel()
	r, dir, spawn := scenarioRig(t, `{"default": {"model": "`+haiku+`"}}`)
	set := func(s contract.NamedScenario, want int) {
		t.Helper()
		if status, answer := r.raw(http.MethodPost, contract.RouteScenarios, s); status != want {
			t.Errorf("set %+v = %d %s, want %d", s, status, answer, want)
		}
	}
	list := func() string {
		t.Helper()
		var got contract.ScenarioList
		if status := r.do(http.MethodGet, contract.RouteScenarios, nil, &got); status != http.StatusOK {
			t.Fatalf("list = %d", status)
		}
		var lines []string
		for _, s := range got.Scenarios {
			line := s.Name + ":" + s.Model + "@" + s.Effort
			if s.Disabled {
				line += " off"
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, " ")
	}
	set(contract.NamedScenario{Name: "code-review", Model: sonnet, Effort: "high"}, http.StatusNoContent)
	set(contract.NamedScenario{Name: "translate", Description: "put a text into another language"}, http.StatusNoContent)
	set(contract.NamedScenario{Name: "search", Disabled: true}, http.StatusNoContent)
	if got, want := list(), "advising:@ code-review:"+sonnet+"@high investigation:@ plan-review:@ reading:@ search:@ off translate:@"; got != want {
		t.Errorf("scenarios = %s\nwant %s", got, want)
	}
	// The command sends back the description it listed, and the file keeps only what is the person's.
	set(contract.NamedScenario{Name: "advising", Description: builtInScenarios["advising"]}, http.StatusNoContent)
	if raw, err := os.ReadFile(filepath.Join(dir, contract.ModelsFile)); err != nil || strings.Contains(string(raw), "advising") {
		t.Errorf("the file holds a scenario nobody changed: %s (%v)", raw, err)
	}
	if res := spawn(contract.SpawnArgs{Scenario: "code-review"}); res.Metadata[contract.MetaChildModel] != sonnet {
		t.Errorf("the next spawn: %+v, want it on %s", res, sonnet)
	}

	for _, bad := range []contract.NamedScenario{
		{Name: "", Effort: "high"},
		{Name: "two words", Effort: "high"},
		{Name: "search", Context: "bogus"},
		{Name: "search", Model: "nobody/nothing"},
		{Name: "search", Model: sonnet, Effort: "bogus"},
	} {
		set(bad, http.StatusBadRequest)
	}

	for _, name := range []string{"code-review", "translate", "search"} {
		set(contract.NamedScenario{Name: name}, http.StatusNoContent)
	}
	raw, err := os.ReadFile(filepath.Join(dir, contract.ModelsFile))
	if err != nil || strings.Contains(string(raw), "scenarios") || !strings.Contains(string(raw), haiku) {
		t.Errorf("after all are cleared the file is %s (%v)", raw, err)
	}
}
