package window

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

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

// copyReport copies the report of a conversation, and leaves the clipboard alone
// when it cannot be written.
func (a *App) copyReport(c *ui.Context, cv *conversation) {
	report, err := a.contextJSON(cv)
	if err != nil {
		cv.problem.Set(problemOf("The report could not be copied", err))
		return
	}
	c.WriteClipboard(report)
}

// contextJSON writes the ledger and the context of a conversation as JSON,
// as they are when it is called. A handler calls it.
func (a *App) contextJSON(cv *conversation) (string, error) {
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
	return string(raw), err
}
