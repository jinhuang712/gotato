package window

import (
	"encoding/json"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// cacheLine says how much of the input was read from the prompt cache, or
// nothing when no input was sent yet.
func cacheLine(u models.Usage) string {
	if u.InputTokens == 0 {
		return ""
	}
	return fmt.Sprintf("%.0f%% of the input read from the cache", timeline.CacheRate(u)*percent)
}

// reuseLine says when the last request could not read from the cache all
// that the request before it had cached, so the provider wrote that part of
// the prompt again. turns are the Turns alone: the request of a compaction is
// not the last request the line speaks of. It says nothing while the cache is
// read as expected, and nothing for a provider that reports no cache. A
// request still in flight has used nothing yet and is passed over.
func reuseLine(turns []timeline.TurnUsage) string {
	var ended []models.Usage
	for _, t := range turns {
		if t.Usage.InputTokens > 0 {
			ended = append(ended, t.Usage)
		}
	}
	if len(ended) < 2 {
		return ""
	}
	last, before := ended[len(ended)-1], ended[len(ended)-2]
	cached := before.CacheReadTokens + before.CacheWriteTokens
	switch {
	case cached == 0 || last.CacheReadTokens >= cached:
		return ""
	case last.CacheReadTokens == 0:
		return "The last request could not reuse the cache"
	default:
		return "The last request reused only part of the cache"
	}
}

// contextReport is what Copy report as JSON writes: the ledger and the context of a
// conversation.
type contextReport struct {
	Context struct {
		timeline.Context

		WindowTokens int `json:"window_tokens,omitempty"`
	} `json:"context"`
	Turns           []timeline.TurnUsage `json:"turns"`
	Totals          models.Usage         `json:"totals"`
	CacheRate       float64              `json:"cache_rate"`
	CostUSD         *float64             `json:"cost_usd,omitempty"`
	AverageSpeedTPS *float64             `json:"average_speed_tps,omitempty"`
	Compactions     []core.Compaction    `json:"compactions,omitempty"`
}

// contextJSON writes the ledger and the context of a conversation as JSON,
// as they are when it is called. A handler calls it.
func (a *App) contextJSON(cv *conversation) string {
	state := cv.live.Peek()
	var r contextReport
	r.Context.Context = state.Context()
	r.Context.WindowTokens = a.picker.windowTokens()
	r.Turns = state.Turns()
	requests := state.Requests()
	r.Totals = timeline.Sum(requests)
	r.CacheRate = timeline.CacheRate(r.Totals)
	if cost, ok := a.usage.spent(requests); ok {
		r.CostUSD = &cost
	}
	if speed, ok := timeline.AverageSpeed(requests); ok {
		r.AverageSpeedTPS = &speed
	}
	for _, it := range compactionItems(state) {
		r.Compactions = append(r.Compactions, *it.Compaction)
	}
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(raw)
}
