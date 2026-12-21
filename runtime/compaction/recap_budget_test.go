package compaction_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

func TestHistoryBudgetAdvice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, footer      string
		soft, fixed, want int
		ask               bool
	}{
		{"20K across all segments", "history_tokens=20000", 400000, 0, 10000, true},
		{"missing", "", 400000, 0, 21750, true},
		{"outside the lower ceiling", "history_tokens=20000", 100000, 0, 3000, true},
		{"below minimum", "history_tokens=3999", 400000, 0, 21750, true},
		{"at minimum", "history_tokens=4000", 400000, 0, 2000, true},
		{"not a number", "history_tokens=20K", 400000, 0, 21750, true},
		{"overflowing number", "history_tokens=18446744073709571616", 400000, 0, 21750, true},
		{"ambiguous", "history_tokens=7000\nhistory_tokens=20000", 400000, 0, 21750, true},
		{"no choice", "history_tokens=4000", 10000, 0, 1250, false},
		{"fixed by caller", "history_tokens=20000", 400000, 25000, 12500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			threeRuns(f)
			model := testkit.NewFakeModel(testkit.Text(goodRecap + "\n" + tc.footer))
			var got compaction.SegmentInfo
			c := compaction.Compactor{
				SoftCeilingTokens: tc.soft, Recap: compaction.ModelRecap{Model: model},
				Builder: buildFunc(func(closed []models.Message, info compaction.SegmentInfo) (core.Segment, error) {
					got = info
					return compaction.CodeSegments{}.Build(closed, info)
				}),
			}
			result := mustCompact(t, f.rec, c, compaction.CompactConfig{SegmentBudgetTokens: tc.fixed}, compaction.WithRecapContext(f.contextOf(nil)))
			req, _ := model.LastRequest()
			ask := models.TextOf(req.Messages[len(req.Messages)-1])
			if model.Calls() != 1 || strings.Contains(ask, "history_tokens=") != tc.ask {
				t.Errorf("calls %d, want advice request %v", model.Calls(), tc.ask)
			}
			if got.BudgetTokens != tc.want || got.Recap != strings.TrimSpace(goodRecap) || strings.Contains(dump(f.rec.Messages()), "history_tokens=") {
				t.Errorf("budget %d, want %d, Recap %q", got.BudgetTokens, tc.want, got.Recap)
			}
			if !tc.ask && result.Compaction.SuggestedBudgetTokens != 0 {
				t.Error("a fixed budget recorded advice")
			}
		})
	}
}

func TestAutoCompactionAppliesAdviceToOneCloseAndMerge(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 5, nil)
	compactCountedStretch(t, f)
	f.user("next", "keep this", 504)
	writer := testkit.NewFakeModel(testkit.Text(goodRecap+"\nhistory_tokens=4000"), testkit.Text(goodRecap))
	var states []int
	var one int
	auto := compaction.AutoCompact(f.rec, compaction.Compactor{
		CeilingTokens: 400000,
		Cut:           compaction.TailBudget{KeepMessages: 1},
		Recap:         compaction.ModelRecap{Model: writer},
		Trigger: triggerFunc(func(state compaction.TurnState) (core.CompactionWhy, bool) {
			states = append(states, state.BudgetTokens)
			return core.CompactionWhyOnDemand, len(states) == 1
		}),
		Builder: buildFunc(func(closed []models.Message, info compaction.SegmentInfo) (core.Segment, error) {
			one = info.BudgetTokens
			return compaction.CodeSegments{}.Build(closed, info)
		}),
	})
	for _, run := range []models.RunID{"next", "later"} {
		if _, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: run, Turn: 1, Request: models.ModelRequest{Messages: f.rec.Messages()}}); err != nil {
			t.Fatal(err)
		}
	}
	last, runs := auto.Last()
	if runs != 1 || one != 1000 || last.Merge == nil || !last.Merge.Merged || last.Merge.BudgetTokens != 2000 || writer.Calls() != 2 {
		t.Fatalf("one segment %d, merge %+v, calls %d", one, last.Merge, writer.Calls())
	}
	if len(states) != 2 || states[0] != 21750 || states[1] != 21750 {
		t.Errorf("trigger budgets %v", states)
	}
	merge, _ := writer.LastRequest()
	if strings.Contains(models.TextOf(merge.Messages[0]), "history_tokens=") {
		t.Fatal("advice in merge request")
	}
	records := f.reload().Compactions()
	closed, merged := records[len(records)-2], records[len(records)-1]
	if closed.SuggestedBudgetTokens != 4000 || merged.SuggestedBudgetTokens != 0 {
		t.Fatalf("saved close and merge budgets %d and %d", closed.SuggestedBudgetTokens, merged.SuggestedBudgetTokens)
	}
}

func TestOnlyOneFinalModelLineCanSetTheBudget(t *testing.T) {
	t.Parallel()
	const recap = "## What happened\n- audit\n## Decisions\n- keep the seal"
	const footer = "\nhistory_tokens=5000"
	for _, tc := range []struct {
		name, text string
		writer     compaction.RecapWriter
		want       string
	}{
		{"out of place", "## What happened\n- audit" + footer + "\n## Decisions\n- keep the seal", nil, recap},
		{"two different sections", "## What happened\n- audit" + footer + "\n## Decisions\n- keep the seal" + footer, nil, recap},
		{"wrapped", recap + "\n`history_tokens=5000`", nil, recap},
		{"bulleted", recap + "\n- history_tokens=5000", nil, recap},
		{"mentions in prose", recap + " and history_tokens=5000", nil, recap + " and history_tokens=5000"},
		{"free-form writer", "", fixedRecap{recap + footer}, recap + footer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			threeRuns(f)
			writer := tc.writer
			if writer == nil {
				writer = compaction.ModelRecap{Model: testkit.NewFakeModel(testkit.Text(tc.text))}
			}
			result := mustCompact(t, f.rec, compaction.Compactor{Recap: writer}, compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
			if got := f.rec.Segments()[0].Recap; got != tc.want || result.Compaction.SuggestedBudgetTokens != 0 {
				t.Errorf("Recap %q, accepted %d", got, result.Compaction.SuggestedBudgetTokens)
			}
		})
	}
}

// A host can hand off the writer's reply to a later compaction. A writer
// that was never asked for advice must not grant it to that later close.
func TestUnsolicitedBudgetDoesNotTravelWithARecap(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text(goodRecap + "\nhistory_tokens=5000"))
	reply, err := (compaction.ModelRecap{Model: model}).WriteRecap(t.Context(), recapRequest())
	if err != nil || models.TextOf(reply) != strings.TrimSpace(goodRecap) || len(reply.Parts[0].Metadata) != 0 {
		t.Fatalf("unsolicited advice in writer reply: %+v, %v", reply, err)
	}
}

func TestBudgetMentionAtTheStartOfABulletStaysInTheRecap(t *testing.T) {
	t.Parallel()
	const recap = "## What happened\n- history_tokens=4000 was the old config value"
	f := newFixture(t)
	threeRuns(f)
	model := testkit.NewFakeModel(testkit.Text(recap + "\nhistory_tokens=20000"))
	result := mustCompact(t, f.rec, compaction.Compactor{Recap: compaction.ModelRecap{Model: model}}, compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	if got := f.rec.Segments()[0].Recap; got != recap || result.Compaction.SuggestedBudgetTokens != 20000 {
		t.Fatalf("Recap %q, accepted %d", got, result.Compaction.SuggestedBudgetTokens)
	}
}
