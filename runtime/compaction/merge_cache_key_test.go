package compaction_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// recapModel is a model that writes a good Recap and keeps every request.
func recapModel() *testkit.FuncModel {
	return testkit.NewFuncModel(func(context.Context, models.ModelRequest) (testkit.Script, error) {
		return answering(goodRecap), nil
	})
}

// wantKeyOnEvery fails unless model was asked at least want times, each
// request with the cache key key.
func wantKeyOnEvery(t *testing.T, model *testkit.FuncModel, want int, key string) {
	t.Helper()
	requests := model.Requests()
	if len(requests) < want {
		t.Fatalf("the model was asked %d times, want %d", len(requests), want)
	}
	for i, request := range requests {
		if request.CacheKey != key {
			t.Errorf("request %d carries the cache key %q, want %q: a provider that routes by it refuses the request", i, request.CacheKey, key)
		}
	}
}

// The request that writes a merge's Recap carries the Session's cache key on
// every way a merge starts, as every other request of the Session does.
func TestAMergesRecapCarriesTheCacheKey(t *testing.T) {
	t.Parallel()
	t.Run("a merge", func(t *testing.T) {
		f := segmentsFixture(t, 4, numberedRecap{})
		model := recapModel()
		result, err := mergeOldest(f.ctx, f.rec, mergeConfig{BudgetTokens: 1, Recap: compaction.ModelRecap{Model: model}, CacheKey: "conv-1"})
		if err != nil || !result.Merged {
			t.Fatalf("result = %+v, err = %v", result, err)
		}
		wantKeyOnEvery(t, model, 1, "conv-1")
	})
	t.Run("a merge after a Segment closes", func(t *testing.T) {
		f := segmentsFixture(t, 4, numberedRecap{})
		f.reply("tail", "an answer that closes with the tail", 501)
		f.user("next", "a later question", 502)
		model := recapModel()
		c := compaction.Compactor{SegmentBudgetTokens: 1, Cut: compaction.TailBudget{TailTokens: 1}, Recap: compaction.ModelRecap{Model: model}}
		result := f.compact(c)
		if !result.Replaced || result.Merge == nil || !result.Merge.Merged {
			t.Fatalf("result = %+v, merge = %+v", result, result.Merge)
		}
		wantKeyOnEvery(t, model, 2, "gotato-key")
	})
	t.Run("a merge before a Run's first call", func(t *testing.T) {
		model := recapModel()
		l := segmented(t, 4, func(tokens int) compaction.Compactor {
			return compaction.Compactor{SegmentBudgetTokens: tokens - 100, Recap: compaction.ModelRecap{Model: model}}
		})
		agent, err := core.NewSession(context.Background(), core.WithModel(testkit.NewFakeModel(answering("hello again"))),
			core.WithTranscript(l.writer), core.WithExtension(l.auto), core.WithCacheKey("conv-2"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = agent.Close(context.Background()) }()
		if result, err := agent.Prompt(context.Background(), models.UserMessage(fmt.Sprintf("a new question: %s", strings.Repeat("z", 10)))); err != nil || result.Status != core.RunStatusCompleted {
			t.Fatalf("result = %+v, err = %v", result, err)
		}
		if !l.merged() {
			t.Fatal("the Segments past their budget were not merged")
		}
		wantKeyOnEvery(t, model, 1, "conv-2")
	})
}

func TestMergeModelIsUsedForMergesWhileModelWritesRegularRecaps(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 4, numberedRecap{})
	f.reply("tail", "an answer that closes with the tail", 501)
	f.user("next", "a later question", 502)
	mainModel, mergeModel := recapModel(), recapModel()
	writer := compaction.ModelRecap{MergeModel: mergeModel}.WithAgentModel(mainModel)
	c := compaction.Compactor{SegmentBudgetTokens: 1, Cut: compaction.TailBudget{TailTokens: 1}, Recap: writer}
	result := f.compact(c)
	if !result.Replaced || result.Merge == nil || !result.Merge.Merged {
		t.Fatalf("result = %+v, merge = %+v", result, result.Merge)
	}
	if got := len(mainModel.Requests()); got != 1 {
		t.Fatalf("main Model got %d requests, want 1 (the regular compaction recap)", got)
	}
	if got := len(mergeModel.Requests()); got != 1 {
		t.Fatalf("MergeModel got %d requests, want 1 (the segment merge recap)", got)
	}
	wantKeyOnEvery(t, mainModel, 1, "gotato-key")
	wantKeyOnEvery(t, mergeModel, 1, "gotato-key")
}

// tuned is a FuncModel whose configuration holds sampling defaults, as the
// model of an Agent with a reasoning effort has.
type tuned struct {
	*testkit.FuncModel

	sampling models.Sampling
}

func (m tuned) Config() models.ModelConfig {
	config := m.FuncModel.Config()
	config.Sampling = m.sampling
	return config
}

// A merge has no Context to take its sampling from, so its request holds the
// defaults of the model that writes it: the lower effort a team gives
// MergeModel reaches the provider.
func TestAMergesRecapIsAskedWithTheSamplingOfItsModel(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 4, numberedRecap{})
	warmth := 0.5
	model := tuned{recapModel(), models.Sampling{Temperature: &warmth, ReasoningEffort: "low", ReasoningSummary: "auto", MaxTokens: 100}}
	recap := compaction.ModelRecap{Model: recapModel(), MergeModel: model}
	if result, err := mergeOldest(f.ctx, f.rec, mergeConfig{BudgetTokens: 1, Recap: recap}); err != nil || !result.Merged {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	want := models.Sampling{Temperature: &warmth, ReasoningEffort: "low", ReasoningSummary: "auto", MaxTokens: compaction.DefaultRecapMaxTokens}
	if got := model.Requests()[0].Sampling; got != want {
		t.Fatalf("the merge is asked with %+v, want %+v", got, want)
	}
}
