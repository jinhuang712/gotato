package window

import (
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// partCount is how many parts a request holds.
const partCount = 5

// partNames name the parts of a request as the person reads them, in the
// order of look.parts.
var partNames = [partCount]string{"Instruction", "Tools", "Summaries", "Conversation", "Tool results"}

// partTokens are the tokens of the 5 parts of the last request.
func partTokens(ctx timeline.Context) [partCount]int {
	return [...]int{ctx.SystemTokens, ctx.ToolDefsTokens, ctx.SegmentsTokens, ctx.HistoryTokens, ctx.ToolResultsTokens}
}

// partsGap is the room between two parts of the bar, and partsRound rounds
// the corners of a part and of its mark.
const (
	partsGap   = 2
	partsRound = 2
)

// partsBar builds one bar of the 5 parts of a request's Context ctx, each as
// wide as its share and in its color, and an empty bar before the first
// request. The bar shows ctx as it was made: what shows a Context that changes
// makes the bar anew with it.
func (a *App) partsBar(ctx timeline.Context, height float32) ui.Element {
	return ui.Row().Style(s.Height(height), s.NoShrink(true), s.Gap(partsGap)).Children(func() {
		if ctx.TotalTokens == 0 {
			ui.Box().Style(s.Height(s.Fill), s.Grow(1), s.Radius(partsRound), s.Background(a.look.fill2))
		}
		for i, tokens := range partTokens(ctx) {
			if tokens > 0 {
				ui.Box().Style(s.Height(s.Fill), s.Grow(float32(tokens)), s.Radius(partsRound), s.Background(a.look.parts[i]))
			}
		}
	})
}

// partMark builds the mark of part i of a request: a small square in its
// color.
func (a *App) partMark(i int) {
	ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.NoShrink(true), s.Radius(partsRound), s.Background(a.look.parts[i]))
}

// partsList builds the bar of a request's parts at a height and under it one
// row per part it holds, with its tokens and its share.
func (a *App) partsList(ctx timeline.Context, height float32) {
	a.partsBar(ctx, height).Style(s.Margin(gapLoose, 0, gapLoose, 0))
	for i, tokens := range partTokens(ctx) {
		if tokens > 0 {
			a.partRow(i, tokens, ctx.TotalTokens)
		}
	}
}

// modelNamed finds the catalog's model a reply names that passes want: the
// entry of that ID or of that name at its provider, else of the name the
// model's own starts with, as a provider may add a date.
func (a *App) modelNamed(model string, want func(contract.ModelInfo) bool) (contract.ModelInfo, bool) {
	for _, names := range []func(id, model string) bool{namesExactly, namesByPrefix} {
		for _, m := range a.catalog.Get().Models {
			if want(m) && names(m.ID, model) {
				return m, true
			}
		}
	}
	return contract.ModelInfo{}, false
}

// ratesOf finds the rates of the model a reply names.
func (a *App) ratesOf(model string) (contract.Rates, bool) {
	m, ok := a.modelNamed(model, func(m contract.ModelInfo) bool { return m.Rates != nil })
	if !ok {
		return contract.Rates{}, false
	}
	return *m.Rates, true
}

// namesExactly reports whether a reply's model is the catalog's model id:
// its whole ID or its name at its provider.
func namesExactly(id, model string) bool {
	_, name, _ := strings.Cut(id, modelSeparator)
	return id == model || name == model
}

// namesByPrefix reports whether a reply's model starts with the name of
// the catalog's model id at its provider.
func namesByPrefix(id, model string) bool {
	_, name, _ := strings.Cut(id, modelSeparator)
	return model != "" && name != "" && strings.HasPrefix(model, name)
}

// turnCost is what one request cost, when its model has rates.
func (a *App) turnCost(t timeline.TurnUsage) (float64, bool) {
	rates, ok := a.ratesOf(t.Model)
	if !ok {
		return 0, false
	}
	return timeline.Cost(t.Usage, rates), true
}

// splitOf is what one request cost by kind of token, when its model has rates.
func (a *App) splitOf(t timeline.TurnUsage) (timeline.CostSplit, bool) {
	rates, ok := a.ratesOf(t.Model)
	if !ok {
		return timeline.CostSplit{}, false
	}
	return timeline.CostBy(t.Usage, rates), true
}

// spent is what the conversation cost so far. It is known only when every
// request that used tokens has rates.
func (a *App) spent(turns []timeline.TurnUsage) (float64, bool) {
	total, known := 0.0, false
	for _, t := range turns {
		if t.Usage == (models.Usage{}) {
			continue
		}
		cost, ok := a.turnCost(t)
		if !ok {
			return 0, false
		}
		total, known = total+cost, true
	}
	return total, known
}

// percent turns a share into a percentage, and half is half of one.
const (
	percent = 100
	half    = 0.5
)

// shareText writes a share between 0 and 1 as a percentage, and one above
// nothing but under 1% as "<1%", so a share in use never reads as none.
func shareText(v float64) string {
	if v > 0 && v*percent < half {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", v*percent)
}

// The amounts below which a cost is written with more digits, or as less
// than the smallest it writes.
const (
	moneyCents = 1.0
	moneyTiny  = 0.001
)

// money writes a cost in US dollars: $1.24, $0.042, or <$0.001.
func money(v float64) string {
	switch {
	case v >= moneyCents:
		return fmt.Sprintf("$%.2f", v)
	case v > 0 && v < moneyTiny:
		return "<$0.001"
	default:
		return fmt.Sprintf("$%.3f", v)
	}
}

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
	r.Context.WindowTokens = a.windowTokens()
	r.Turns = state.Turns()
	requests := state.Requests()
	r.Totals = timeline.Sum(requests)
	r.CacheRate = timeline.CacheRate(r.Totals)
	if cost, ok := a.spent(requests); ok {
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

// compactionItems keeps the timeline IDs that link dividers to their rows.
func compactionItems(state *timeline.State) []*timeline.Item {
	var out []*timeline.Item
	for _, it := range state.Items() {
		if it.Kind == timeline.ItemCompaction && it.Compaction != nil {
			out = append(out, it)
		}
	}
	return out
}

// compact compacts the conversation's history now.
func (a *App) compact(cv *conversation) {
	if a.cfg.Backend == nil || cv == nil {
		return
	}
	go func() {
		if err := a.cfg.Backend.Compact(a.ctx, cv.id); err != nil {
			a.cfg.Post(func() { cv.problem.Set(err.Error()) })
		}
	}()
}
