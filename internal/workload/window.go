package workload

import (
	"context"
	"strconv"
	"sync"

	"github.com/jinhuang712/gotato/internal/reftasks"
	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// WindowReport is what a task with a window (reftasks.Task.Window) measured:
// the size of every request against the window of its fake Model, and what the
// compactions did (GOALS.md O4, M1 and M3). Sizes are tokens by the
// estimate the fake Model reports as its input (reftasks.RequestTokens), not a
// provider's count.
type WindowReport struct {
	// Window is the Model's window, in tokens.
	Window int `json:"window"`
	// Requests counts the Turns' requests the Model accepted, and
	// OverWindow those it refused for being longer than the window (O4
	// wants 0). A request that asks for a Recap is counted apart.
	Requests    int `json:"requests"`
	OverWindow  int `json:"over_window"`
	RecapAsks   int `json:"recap_asks"`
	RecapOver   int `json:"recap_over_window"`
	MaxRequest  int `json:"max_request_tokens"`
	Compactions int `json:"compactions"`
	Merges      int `json:"merges"`
	// TokensAtTurn is the size of the request at the Turns M1 names, in
	// the first play: it should level off, not grow with the Session's age.
	TokensAtTurn []TurnTokens `json:"tokens_at_turn,omitempty"`
	// Recap is what the model's Recap cost, when the task turned it on
	// (M3).
	Recap *RecapCost `json:"recap,omitempty"`
}

// TurnTokens is the size of the request at one Turn.
type TurnTokens struct {
	Turn   int `json:"turn"`
	Tokens int `json:"tokens"`
}

// RecapCost is the cost of the calls that wrote the Recaps of a task's
// compactions and merges, in the tokens the fake Model reported, against what
// the compactions took out of the Context.
type RecapCost struct {
	Calls        int    `json:"calls"`
	InputTokens  uint64 `json:"input_tokens"`
	OutputTokens uint64 `json:"output_tokens"`
	// Closings counts the compactions that closed a Segment, and
	// TakenOutTokens is what they took out of the Context, summed: the
	// tokens before less the tokens after.
	Closings       int `json:"closings"`
	TakenOutTokens int `json:"taken_out_tokens"`
}

// turnsReported are the Turns whose request size M1 names.
var turnsReported = []int{1, 10, 100, 1000, 2000}

// windowModel gives a fake Model a window, counts every request against it,
// and refuses one over it as a provider would, before any output.
type windowModel struct {
	models.Model

	window int

	mu     sync.Mutex
	series map[string]*windowSeries
}

type windowSeries struct {
	tokens                              []int
	over, recapAsks, recapOver, largest int
}

func newWindowModel(model models.Model, window int) *windowModel {
	return &windowModel{Model: model, window: window, series: map[string]*windowSeries{}}
}

// Config gives the Runner the Model's window, so it takes the default ceiling
// from it.
func (m *windowModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(m.window)}}
}

// Stream implements models.Model.
func (m *windowModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	tokens := reftasks.RequestTokens(request)
	recap := false
	if n := len(request.Messages); n > 0 {
		text := models.TextOf(request.Messages[n-1])
		recap = itext.IsRecapAsk(text)
	}
	m.mu.Lock()
	s := m.series[request.CacheKey]
	if s == nil {
		s = &windowSeries{}
		m.series[request.CacheKey] = s
	}
	s.largest = max(s.largest, tokens)
	switch {
	case recap && tokens > m.window:
		s.recapAsks++
		s.recapOver++
	case recap:
		s.recapAsks++
	case tokens > m.window:
		s.over++
	default:
		s.tokens = append(s.tokens, tokens)
	}
	m.mu.Unlock()
	if tokens > m.window {
		return nil, refusal{limit: m.window, tokens: tokens}
	}
	return m.Model.Stream(ctx, request)
}

// seriesOf returns what the Model saw for the Session whose cache key it is.
func (m *windowModel) seriesOf(cacheKey string) windowSeries {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.series[cacheKey]; s != nil {
		return *s
	}
	return windowSeries{}
}

// refusal is how a provider refuses a request longer than its window.
type refusal struct{ limit, tokens int }

func (r refusal) Error() string {
	return "prompt is too long: " + strconv.Itoa(r.tokens) + " tokens > " + strconv.Itoa(r.limit) + " maximum"
}
func (refusal) ContextOverflow() bool { return true }
func (r refusal) ContextLimit() int   { return r.limit }

// add adds what one play's Model series and final Record show to
// the task's report.
func (r *WindowReport) add(s windowSeries, rec *record.Record) {
	r.Requests += len(s.tokens)
	r.OverWindow += s.over
	r.RecapAsks += s.recapAsks
	r.RecapOver += s.recapOver
	r.MaxRequest = max(r.MaxRequest, s.largest)
	if rec == nil {
		return
	}
	cost := r.addCompactions(rec)
	if cost.Calls > 0 {
		r.addRecapCost(cost)
	}
}

// addFirst is add for the first play of a task, which also records the size of
// the request at the Turns M1 names.
func (r *WindowReport) addFirst(s windowSeries, rec *record.Record) {
	for _, turn := range turnsReported {
		if turn <= len(s.tokens) {
			r.TokensAtTurn = append(r.TokensAtTurn, TurnTokens{Turn: turn, Tokens: s.tokens[turn-1]})
		}
	}
	r.add(s, rec)
}

// addCompactions counts the compactions and merges of rec, and returns the cost
// of the Recaps they wrote.
func (r *WindowReport) addCompactions(rec *record.Record) RecapCost {
	var cost RecapCost
	for _, c := range rec.Compactions() {
		r.Compactions++
		if len(c.Merged) > 0 {
			r.Merges++
		}
		if c.RecapUsage != nil {
			cost.Calls++
			cost.InputTokens += c.RecapUsage.InputTokens
			cost.OutputTokens += c.RecapUsage.OutputTokens
		}
		if len(c.Merged) == 0 && c.Segment > 0 {
			cost.Closings++
			cost.TakenOutTokens += max(c.TokensBefore-c.TokensAfter, 0)
		}
	}
	return cost
}

// addRecapCost adds one play's Recap cost to the task's.
func (r *WindowReport) addRecapCost(cost RecapCost) {
	if r.Recap == nil {
		r.Recap = &RecapCost{}
	}
	r.Recap.Calls += cost.Calls
	r.Recap.InputTokens += cost.InputTokens
	r.Recap.OutputTokens += cost.OutputTokens
	r.Recap.Closings += cost.Closings
	r.Recap.TakenOutTokens += cost.TakenOutTokens
}
