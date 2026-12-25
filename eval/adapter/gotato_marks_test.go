package adapter

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// A compaction that closed a Segment and one that merged give a mark each
// before the next request, the merge with the count of Segments it replaced,
// each with the request that wrote its Recap; one with no Recap has none.
func TestACompactionGivesAMarkWithItsMergeAndItsRecap(t *testing.T) {
	reply := models.Message{ID: "r1", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}
	events := []core.Event{
		core.RunStarted{RunID: "run-1"},
		core.ReplyEnded{RunID: "run-1", Turn: 1, Message: reply},
		core.CompactionEnded{Compaction: &core.Compaction{Segment: 3, RecapUsage: &models.Usage{InputTokens: 900, OutputTokens: 40, CacheReadTokens: 800}}},
		core.CompactionEnded{Compaction: &core.Compaction{Segment: 4, Merged: []int{1, 2, 3}, RecapUsage: &models.Usage{InputTokens: 300, OutputTokens: 20}}},
		core.ReplyEnded{RunID: "run-1", Turn: 2, Message: reply},
		core.CompactionEnded{Compaction: &core.Compaction{Segment: 5}},
		core.CompactionEnded{},
	}
	marks := parseGotato(events).Marks
	if len(marks) != 4 {
		t.Fatalf("marks = %+v", marks)
	}
	closed, merged := marks[0], marks[1]
	if closed.Kind != trace.MarkCompaction || closed.Before != 1 || closed.Merged != 0 || closed.Recap == nil ||
		closed.Recap.InputTokens != 900 || closed.Recap.OutputTokens != 40 || closed.Recap.CacheReadTokens != 800 {
		t.Errorf("the compaction's mark = %+v with the Recap %+v", closed, closed.Recap)
	}
	if merged.Before != 1 || merged.Merged != 3 || merged.Recap == nil || merged.Recap.InputTokens != 300 {
		t.Errorf("the merge's mark = %+v with the Recap %+v", merged, merged.Recap)
	}
	if marks[2].Before != 2 || marks[2].Recap != nil || marks[3].Recap != nil || marks[3].Merged != 0 {
		t.Errorf("the marks with no Recap = %+v, %+v", marks[2], marks[3])
	}
}

// A compaction that failed gives a mark of its own, with its cause, what the
// agent said of it, and the request its Recap spent.
func TestAFailedCompactionGivesAMarkWithWhy(t *testing.T) {
	refused := "HTTP 400: Request is missing x-opencode-session"
	events := []core.Event{
		core.RunStarted{RunID: "run-1"},
		core.CompactionFailed{
			Why: core.CompactionWhyPastBudget, Cause: models.CodeModelFailure, Error: refused,
			RecapUsage: &models.Usage{InputTokens: 10, OutputTokens: 0},
		},
		core.CompactionFailed{Why: core.CompactionWhyPastSoftCeiling, Cause: models.CodeCanceled},
	}
	marks := parseGotato(events).Marks
	if len(marks) != 2 {
		t.Fatalf("marks = %+v", marks)
	}
	if m := marks[0]; m.Kind != trace.MarkCompactionFailed || m.Why != string(core.CompactionWhyPastBudget) ||
		m.Cause != "model_failure" || m.Error != refused || m.Recap == nil || m.Recap.InputTokens != 10 {
		t.Errorf("the failed compaction's mark = %+v", m)
	}
	if m := marks[1]; m.Kind != trace.MarkCompactionFailed || m.Cause != "canceled" || m.Error != "" || m.Recap != nil {
		t.Errorf("the canceled compaction's mark = %+v", m)
	}
}

// The mark of a compaction, failed ones too, says its trigger and how long it
// and its Recap took.
func TestCompactionMarksCarryDurations(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	events := []core.Event{
		core.CompactionStarted{Time: t0, Why: core.CompactionWhyPastSoftCeiling},
		core.CompactionEnded{Time: t0.Add(15 * time.Second), Why: core.CompactionWhyPastSoftCeiling, Compaction: &core.Compaction{Segment: 1, ElapsedMS: 12800, RecapElapsedMS: 12400}},
		core.CompactionStarted{Time: t0.Add(20 * time.Second), Why: core.CompactionWhyOnDemand},
		core.CompactionEnded{Time: t0.Add(22 * time.Second), Why: core.CompactionWhyOnDemand, Compaction: &core.Compaction{Segment: 2, ElapsedMS: 1900}},
		core.CompactionStarted{Time: t0.Add(30 * time.Second), Why: core.CompactionWhyPastBudget},
		core.CompactionFailed{Time: t0.Add(31 * time.Second), Why: core.CompactionWhyPastBudget, Cause: models.CodeModelFailure, ElapsedMS: 950, RecapElapsedMS: 900},
	}
	marks := parseGotato(events).Marks
	if len(marks) != 3 {
		t.Fatalf("marks = %+v", marks)
	}
	if marks[0].DurationMS == nil || *marks[0].DurationMS != 12800 || marks[0].RecapDurationMS == nil || *marks[0].RecapDurationMS != 12400 {
		t.Errorf("mark 0 = %+v", marks[0])
	}
	if marks[1].Why != string(core.CompactionWhyOnDemand) || marks[1].DurationMS == nil || *marks[1].DurationMS != 1900 || marks[1].RecapDurationMS != nil {
		t.Errorf("mark 1 = %+v", marks[1])
	}
	if marks[2].Why != string(core.CompactionWhyPastBudget) || marks[2].DurationMS == nil || *marks[2].DurationMS != 950 ||
		marks[2].RecapDurationMS == nil || *marks[2].RecapDurationMS != 900 {
		t.Errorf("mark 2 = %+v", marks[2])
	}
}

// A closed Segment can have no model Recap. This is distinct from a
// compaction that failed and left the Context unchanged.
func TestTraceKeepsCompactionEstimatesAndRecapFailure(t *testing.T) {
	marks := parseGotato([]core.Event{
		core.CompactionEnded{Why: core.CompactionWhyPastSoftCeiling, Compaction: &core.Compaction{
			TokensBefore: 16725, TokensAfter: 3210, Recap: "none", RecapError: "empty_recap",
		}},
	}).Marks
	if m := marks[0]; m.Kind != trace.MarkCompaction || m.Why != string(core.CompactionWhyPastSoftCeiling) || m.TokensBefore != 16725 || m.TokensAfter != 3210 || m.RecapError != "empty_recap" {
		t.Errorf("incomplete compaction mark: %+v", m)
	}
}

func TestTraceKeepsAcceptedHistoryBudget(t *testing.T) {
	marks := parseGotato([]core.Event{
		core.CompactionEnded{Compaction: &core.Compaction{TokensAfter: 26000, SuggestedBudgetTokens: 20000}},
		core.CompactionEnded{Compaction: &core.Compaction{TokensAfter: 3000}},
	}).Marks
	if marks[0].SuggestedBudgetTokens != 20000 || marks[1].SuggestedBudgetTokens != 0 {
		t.Errorf("history budgets in marks: %+v", marks)
	}
}
