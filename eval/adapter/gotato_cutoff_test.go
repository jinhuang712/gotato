package adapter

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// A reply that was cut off and sent again names no tokens, so the readings of
// neighboring requests are the ones they would be without it, its cost is told
// apart as unknown, and the trace reads the same from its file.
func TestAReplyCutOffAndSentAgainMovesNoReading(t *testing.T) {
	ended := func(turn models.TurnNumber, input, cached uint64) core.Event {
		return core.ReplyEnded{RunID: "run", Turn: turn, Message: models.Message{
			Role: models.RoleAssistant, Usage: models.Usage{InputTokens: input, OutputTokens: 10, CacheReadTokens: cached, CacheWriteTokens: input - cached},
		}}
	}
	result := core.ToolResultCommitted{CallID: "call", Message: models.Message{Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "a result"}}}}
	cutOff := core.ReplyCutOff{RunID: "run", Turn: 2, Message: models.Message{Role: models.RoleAssistant}}
	clean := []core.Event{ended(1, 1000, 0), result, ended(2, 1500, 1000), ended(3, 2100, 1500)}
	broken := []core.Event{ended(1, 1000, 0), result, cutOff, ended(2, 1500, 1000), ended(3, 2100, 1500), cutOff}

	read := func(events []core.Event) (trace.Trace, metrics.Result) {
		tr := parseGotato(events)
		tr.Env.Rates = &catalog.Rates{Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25}
		return tr, metrics.Of(tr, metrics.Verdict{}, nil)
	}
	_, want := read(clean)
	tr, got := read(broken)
	if want.CacheBreaks == nil || *want.CacheBreaks != 0 || want.ToolResultShare == nil || want.ContextGrowth == nil || *want.ContextGrowth != 550 || want.CostUSD == nil {
		t.Fatalf("the clean trial reads %+v", want)
	}
	if got.CostUSD == nil || math.Abs(*got.CostUSD-*want.CostUSD) > 1e-12 || got.UnpricedRequests != 2 || want.UnpricedRequests != 0 {
		t.Errorf("the cost is %v with %d requests of unknown cost, want %v and 2", got.CostUSD, got.UnpricedRequests, *want.CostUSD)
	}
	if spent := metrics.Spend(tr); len(spent) != 5 || spent[1] != spent[0] {
		t.Errorf("the dollars so far are %v", spent)
	}
	got.Requests, got.CostUSD, got.UnpricedRequests = want.Requests, want.CostUSD, 0
	gotJSON, gotErr := json.Marshal(got)
	wantJSON, wantErr := json.Marshal(want)
	if gotErr != nil || wantErr != nil || !slices.Equal(gotJSON, wantJSON) {
		t.Errorf("the trial with replies that were cut off reads\n%s, want\n%s", gotJSON, wantJSON)
	}
	raw, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	var kept trace.Trace
	if err := json.Unmarshal(raw, &kept); err != nil || !reflect.DeepEqual(kept.Requests, tr.Requests) {
		t.Errorf("the requests read back as %+v, %v; want %+v", kept.Requests, err, tr.Requests)
	}
}
