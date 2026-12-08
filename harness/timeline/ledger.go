package timeline

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// TurnUsage is what one model request of the conversation used: a Turn's, or
// the one that wrote the Recap of a compaction.
type TurnUsage struct {
	// Number counts the Turns of the conversation from 1, across its Runs. It
	// is 0 for the request of a compaction, which is not a Turn.
	Number int `json:"number"`
	// Run is empty for a compaction between two Runs.
	Run   models.RunID      `json:"run_id"`
	Turn  models.TurnNumber `json:"turn"`
	Model string            `json:"model,omitempty"`
	Usage models.Usage      `json:"usage"`
	// FirstToken is the time from the start of the model call (reply_started)
	// to the first output: a delta, the first kept part on a replay, or the
	// end of a reply that is only tool calls, which streams no delta. Zero
	// is not known.
	FirstToken time.Duration `json:"first_token_ns,omitempty"`
	// Elapsed is how long the whole Turn took, tools included.
	Elapsed time.Duration `json:"elapsed_ns,omitempty"`
	// StartedAt is when the model call last started (reply_started), so a
	// retried call counts from its last start; for the request of a
	// compaction it is when the compaction ended. Zero is not known.
	StartedAt time.Time `json:"started_at,omitzero"`
	// Compacted says a compaction ended since the Turn before, whether or not
	// a model wrote its Recap. It is false on the request of a compaction.
	Compacted bool `json:"compacted,omitempty"`
	// Request is the estimated size of the request. Nil is not known: a Record
	// written before the parts of a request were kept has none. The value is
	// never changed once set, so rows compare by it.
	Request *RequestTokens `json:"request,omitempty"`
}

// RequestTokens is a request's estimated tokens, as its context_built Event
// gives them.
type RequestTokens struct {
	// Total is the whole request.
	Total int `json:"total"`
	// Setup is the instruction and the definitions of the Tools together.
	Setup int `json:"setup,omitempty"`
	// Results are the Tool results by the Tool's name, in the order the request
	// first holds them.
	Results []ToolTokens `json:"results,omitempty"`
}

// ToolTokens is the estimated tokens of the results of one Tool.
type ToolTokens struct {
	Tool   string `json:"tool"`
	Tokens int    `json:"tokens"`
}

// requestOf folds the parts of a request into what a row keeps, or nil when
// there are none.
func requestOf(parts []core.ContextPart) *RequestTokens {
	if len(parts) == 0 {
		return nil
	}
	r := &RequestTokens{}
	for _, p := range parts {
		r.Total += p.Tokens
		switch p.Kind {
		case core.ContextPartKindInstruction, core.ContextPartKindTools:
			r.Setup += p.Tokens
		case core.ContextPartKindToolResult:
			r.Results = append(r.Results, ToolTokens{Tool: p.Name, Tokens: p.Tokens})
		}
	}
	return r
}

// turnClock times the Turn in flight.
type turnClock struct {
	// open is the index of the Turn in flight in requests, or -1.
	open int
	// replyAt is when the last model call of the Turn started, and heard
	// says its first output came.
	replyAt time.Time
	heard   bool
}

// Turns returns one row per Turn, oldest first.
func (s *State) Turns() []TurnUsage {
	return slices.DeleteFunc(s.Requests(), func(t TurnUsage) bool { return t.Number == 0 })
}

// Requests returns one row per Turn and per request of a compaction, in the
// order they were sent: all the conversation paid for.
func (s *State) Requests() []TurnUsage { return slices.Clone(s.requests) }

// applyTurns folds the Events that make the usage ledger.
func (s *State) applyTurns(e core.Event) bool {
	switch e := e.(type) {
	case core.TurnStarted:
		s.clock = turnClock{open: len(s.requests)}
		s.turns++
		s.requests = append(s.requests, TurnUsage{Number: s.turns, Run: e.RunID, Turn: e.Turn, Compacted: s.compacted})
		s.compacted = false
	case core.ContextBuilt:
		// A request built again in the Turn, after a compaction or a refusal as
		// too long, replaces the one before it.
		if t := s.openTurn(); t != nil {
			t.Request = requestOf(e.Parts)
		}
	case core.ReplyStarted:
		// A retried call starts again: the first token is timed from it.
		s.clock.replyAt, s.clock.heard = e.Time, false
		if t := s.openTurn(); t != nil {
			t.StartedAt = e.Time
		}
	case core.TextDelta, core.ReasoningDelta, core.ReplyPartKept:
		s.heard(e.Head().Time)
	case core.ReplyEnded:
		s.answered(e.Model)
		if onlyCalls(e.Message) {
			s.heard(e.Time)
		}
	case core.TurnEnded:
		if t := s.openTurn(); t != nil {
			t.Usage, t.Elapsed = e.Usage, elapsedMS(e.ElapsedMS)
		}
		s.clock.open = -1
	case core.RunEnded:
		s.clock.open = -1
	default:
		return false
	}
	return true
}

// answered names the model that answered the Turn in flight. The requests of
// the compactions made for that Turn went to the same model: the Run's.
func (s *State) answered(model string) {
	t := s.openTurn()
	if t == nil || model == "" {
		return
	}
	t.Model = model
	for i := s.clock.open - 1; i >= 0 && s.requests[i].Number == 0 && s.requests[i].Run == t.Run; i-- {
		s.requests[i].Model = model
	}
}

// Compacted reports whether a compaction ended since the last Turn started:
// the next request sends another prompt. A compaction inside a Turn is on the
// Turn's row.
func (s *State) Compacted() bool { return s.compacted }

// compactionSeen marks the Turn after a compaction, or the Turn in flight
// when the compaction came inside it. A compaction may be done with no model,
// which leaves no row, so the Turn carries the fact.
func (s *State) compactionSeen() {
	if t := s.openTurn(); t != nil {
		t.Compacted = true
		return
	}
	s.compacted = true
}

// recapAsked adds the request that wrote the Recap of a compaction, if a
// model wrote it. A compaction in a Turn comes before the Turn's own request.
// Its model is that of the last Turn answered, until the Turn it was made for
// names its own.
func (s *State) recapAsked(e core.CompactionEnded) {
	if e.Compaction == nil || e.Compaction.RecapUsage == nil {
		return
	}
	row := TurnUsage{Run: e.Running, Usage: *e.Compaction.RecapUsage, StartedAt: e.Time}
	for _, t := range slices.Backward(s.requests) {
		if t.Model != "" {
			row.Model = t.Model
			break
		}
	}
	at := len(s.requests)
	if s.openTurn() != nil {
		at = s.clock.open
		s.clock.open++
	}
	s.requests = slices.Insert(s.requests, at, row)
}

// heard times the first output of the model call in flight.
func (s *State) heard(at time.Time) {
	t := s.openTurn()
	if t == nil || s.clock.heard || s.clock.replyAt.IsZero() {
		return
	}
	s.clock.heard = true
	t.FirstToken = at.Sub(s.clock.replyAt)
}

// onlyCalls reports whether a reply is tool calls with no text or
// reasoning: the calls come whole when the reply ends.
func onlyCalls(m models.Message) bool {
	return len(m.Parts) == 0 && len(m.ToolCalls) > 0
}

// openTurn is the Turn in flight, or nil.
func (s *State) openTurn() *TurnUsage {
	if s.clock.open < 0 || s.clock.open >= len(s.requests) {
		return nil
	}
	return &s.requests[s.clock.open]
}

// Sum adds up the usage of turns.
func Sum(turns []TurnUsage) models.Usage {
	var total models.Usage
	for _, t := range turns {
		total = addUsage(total, t.Usage)
	}
	return total
}

// CacheRate is the share of the prompt tokens of u read from the prompt
// cache, between 0 and 1. The model bridge counts the cached tokens, read and
// written, inside InputTokens (model/anthropic_stream.go adds them), so the
// share is CacheReadTokens over InputTokens.
func CacheRate(u models.Usage) float64 {
	if u.InputTokens == 0 {
		return 0
	}
	return float64(u.CacheReadTokens) / float64(u.InputTokens)
}

// perMillion is the count of tokens Rates are priced per.
const perMillion = 1e6

// CostSplit is what a usage costs by kind of token, in US dollars.
type CostSplit struct {
	// Output is the output tokens.
	Output float64
	// Input is the input sent fresh and the input written to the cache.
	Input float64
	// Cached is the input read from the cache.
	Cached float64
}

// Total is the whole cost.
func (c CostSplit) Total() float64 { return c.Output + c.Input + c.Cached }

// Cost is what u costs at rates, in US dollars, at the tier its prompt size
// falls in.
func Cost(u models.Usage, rates contract.Rates) float64 { return CostBy(u, rates).Total() }

// CostBy splits Cost by kind of token. The input sent fresh is the input
// less what was read from or written to the cache.
func CostBy(u models.Usage, rates contract.Rates) CostSplit {
	rates = rates.At(u.InputTokens)
	cached := u.CacheReadTokens + u.CacheWriteTokens
	fresh := uint64(0)
	if u.InputTokens > cached {
		fresh = u.InputTokens - cached
	}
	return CostSplit{
		Output: float64(u.OutputTokens) * rates.Output / perMillion,
		Input:  (float64(fresh)*rates.Input + float64(u.CacheWriteTokens)*rates.CacheWrite) / perMillion,
		Cached: float64(u.CacheReadTokens) * rates.CacheRead / perMillion,
	}
}

// Saved is what the prompt cache saved on u at rates: what u would have cost
// with every input token sent fresh, less what it cost. It is below 0 while
// what was written to the cache has not been read, as writing costs more than
// plain input.
func Saved(u models.Usage, rates contract.Rates) float64 {
	c := CostBy(u, rates)
	return float64(u.InputTokens)*rates.At(u.InputTokens).Input/perMillion - c.Input - c.Cached
}
