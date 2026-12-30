package harness

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// helpersOf asks for what the helpers of a Session used.
func (r *rig) helpersOf(id string) []contract.Helper {
	r.t.Helper()
	var list contract.HelperList
	if status := r.do(http.MethodGet, strings.ReplaceAll(contract.RouteHelpers, "{id}", id), nil, &list); status != http.StatusOK {
		r.t.Fatalf("helpers = %d", status)
	}
	return list.Helpers
}

// counted is a script whose reply reports what it used.
func counted(script testkit.Script, input, output, read uint64) testkit.Script {
	script[len(script)-1].Usage = models.Usage{InputTokens: input, OutputTokens: output, CacheReadTokens: read, TotalTokens: input + output}
	return script
}

// A Session's helpers are listed with what each used, by the model it ran on
// and at that model's prices, while they run too; a detached Session is not
// one of them.
func TestTheHelpersOfASessionSayWhatTheyUsed(t *testing.T) {
	t.Parallel()
	const other = "anthropic/claude-sonnet-5-5"
	release := make(chan struct{})
	r, _ := newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user, answered := testkit.UserText(req), len(testkit.ToolResults(req)) > 0
		switch {
		case strings.Contains(user, "inline-work"):
			return counted(testkit.Text("inline"), 1000, 100, 400), nil
		case strings.Contains(user, "slow-work") && !answered:
			return counted(testkit.ToolCalls(models.ToolCall{ID: "look", ToolID: "probe", Arguments: []byte(`{}`)}), 2000, 50, 0), nil
		case strings.Contains(user, "slow-work"):
			select {
			case <-release:
			case <-ctx.Done():
			}
			return counted(testkit.Text("slow"), 3000, 60, 2000), nil
		case strings.Contains(user, "own-work"):
			return counted(testkit.Text("detached"), 9000, 900, 0), nil
		case strings.Contains(user, "delegate") && !answered:
			return counted(testkit.ToolCalls(
				spawnOf(t, "inline", contract.SpawnArgs{Prompt: "inline-work"}),
				spawnOf(t, "slow", contract.SpawnArgs{Prompt: "slow-work", Mode: contract.SpawnModeNotify, Model: other}),
				spawnOf(t, "own", contract.SpawnArgs{Prompt: "own-work", Mode: contract.SpawnModeDetach}),
			), 500, 20, 0), nil
		}
		return counted(testkit.Text("ok"), 600, 10, 0), nil
	}, func(c *testConfig) {
		c.Tools = []models.Tool{testkit.NewFakeTool("probe", "seen")}
	})
	parent := r.create(t.TempDir())
	if helpers := r.helpersOf(parent.ID); len(helpers) != 0 {
		t.Fatalf("a new Session has helpers: %+v", helpers)
	}
	if status, code := r.prompt(parent.ID, contract.Prompt{Text: "delegate"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	testkit.Eventually(t, "the parent's Run", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) >= 1 })

	usageOf := func(mode string) (contract.Helper, contract.ModelUsage) {
		for _, helper := range r.helpersOf(parent.ID) {
			if helper.SpawnMode == mode {
				if len(helper.Usage) != 1 {
					return helper, contract.ModelUsage{}
				}
				return helper, helper.Usage[0]
			}
		}
		return contract.Helper{}, contract.ModelUsage{}
	}
	testkit.Eventually(t, "the first request of the helper that runs", func() bool { _, u := usageOf(contract.SpawnModeNotify); return u.Requests == 1 })
	slow, used := usageOf(contract.SpawnModeNotify)
	if !slow.Running || used.Model != other || used.InputTokens != 2000 || !used.Priced {
		t.Errorf("the helper that runs = running %v, %+v", slow.Running, used)
	}
	if got := len(r.helpersOf(parent.ID)); got != 2 {
		t.Errorf("helpers = %d, want the 2 that report back", got)
	}
	inline, used := usageOf(contract.SpawnModeWait)
	if inline.Parent != parent.ID || inline.SpawnCall != "inline" || slow.SpawnCall != "slow" || used.Requests != 1 || used.InputTokens != 1000 || used.OutputTokens != 100 || used.CacheReadTokens != 400 {
		t.Errorf("the inline helper = %+v", inline)
	}

	if last := inline.Last; last == nil || inline.WorkedMS != last.EndedAt.Sub(last.StartedAt).Milliseconds() || slow.WorkedMS != 0 {
		t.Errorf("worked = %d ms and %d ms, want the time of the Run that ended, and none of the one that goes", inline.WorkedMS, slow.WorkedMS)
	}

	close(release)
	testkit.Eventually(t, "the second request", func() bool { _, u := usageOf(contract.SpawnModeNotify); return u.Requests == 2 })
	_, used = usageOf(contract.SpawnModeNotify)
	want := 0.0
	for _, model := range r.catalogOf().Models {
		if model.ID == other {
			want = timeline.Cost(models.Usage{InputTokens: 2000, OutputTokens: 50}, *model.Rates) +
				timeline.Cost(models.Usage{InputTokens: 3000, OutputTokens: 60, CacheReadTokens: 2000}, *model.Rates)
		}
	}
	if want == 0 || math.Abs(used.Cost-want) > 1e-12 {
		t.Errorf("cost = %v, want the %v of both requests at the prices of %s", used.Cost, want, other)
	}
	if !r.noSuchSession(http.MethodGet, contract.RouteHelpers) {
		t.Error("the helpers of an unknown Session are answered")
	}
}

// What a helper of a helper used counts for the Session that began it, and a
// model with no known price says so.
func TestHelpersOfHelpersAreFollowed(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return counted(testkit.Text("ok"), 100, 10, 0), nil
	}, nil)
	root := r.create("")
	made := []string{root.ID}
	for range 2 {
		info, err := r.h.createSpawnedSession(t.Context(), spawnLaunch{
			callerID: made[len(made)-1], group: "g", model: "anthropic/claude-haiku-5-5", effort: "low",
			plan: validatedSpawn{mode: contract.SpawnModeWait, ctxMode: contract.SpawnContextFresh},
		})
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, info.ID)
	}
	helpers := r.helpersOf(root.ID)
	if len(helpers) != 2 || helpers[0].ID != made[1] || helpers[1].ID != made[2] || len(helpers[1].Usage) != 0 {
		t.Fatalf("helpers = %+v, want %v with nothing used", helpers, made[1:])
	}
	unpriced := usageByModel([]helperRequest{{model: "own/model", usage: models.Usage{InputTokens: 5}}}, nil)
	if len(unpriced) != 1 || unpriced[0].Priced || unpriced[0].Cost != 0 {
		t.Errorf("a model with no price = %+v", unpriced)
	}
}
