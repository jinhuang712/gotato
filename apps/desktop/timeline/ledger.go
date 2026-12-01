package timeline

import (
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
)

// TurnUsage is what one Turn of the conversation used: one model request.
type TurnUsage struct {
	// Number counts the Turns of the conversation from 1, across its Runs.
	Number int               `json:"number"`
	Run    models.RunID      `json:"run_id"`
	Turn   models.TurnNumber `json:"turn"`
	Model  string            `json:"model,omitempty"`
	Usage  models.Usage      `json:"usage"`
	// FirstToken is the time from the start of the model call (reply_started)
	// to the first output: a delta, the first kept part on a replay, or the
	// end of a reply that is only tool calls, which streams no delta. Zero
	// is not known.
	FirstToken time.Duration `json:"first_token_ns,omitempty"`
	// Elapsed is how long the whole Turn took, tools included.
	Elapsed time.Duration `json:"elapsed_ns,omitempty"`
}

// turnClock times the Turn in flight.
type turnClock struct {
	// open is the index of the Turn in flight in turns, or -1.
	open int
	// replyAt is when the last model call of the Turn started, and heard
	// says its first output came.
	replyAt time.Time
	heard   bool
}

// Turns returns one row per Turn, oldest first.
func (s *State) Turns() []TurnUsage {
	out := make([]TurnUsage, len(s.turns))
	copy(out, s.turns)
	return out
}

// applyTurns folds the Events that make the usage ledger.
func (s *State) applyTurns(e gotato.Event) bool {
	switch e := e.(type) {
	case gotato.TurnStarted:
		s.clock = turnClock{open: len(s.turns)}
		s.turns = append(s.turns, TurnUsage{Number: len(s.turns) + 1, Run: e.RunID, Turn: e.Turn})
	case gotato.ReplyStarted:
		// A retried call starts again: the first token is timed from it.
		s.clock.replyAt, s.clock.heard = e.Time, false
	case gotato.TextDelta, gotato.ReasoningDelta, gotato.ReplyPartKept:
		s.heard(e.Head().Time)
	case gotato.ReplyEnded:
		if t := s.openTurn(); t != nil && e.Model != "" {
			t.Model = e.Model
		}
		if onlyCalls(e.Message) {
			s.heard(e.Time)
		}
	case gotato.TurnEnded:
		if t := s.openTurn(); t != nil {
			t.Usage, t.Elapsed = e.Usage, elapsedMS(e.ElapsedMS)
		}
		s.clock.open = -1
	case gotato.RunEnded:
		s.clock.open = -1
	default:
		return false
	}
	return true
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
	if s.clock.open < 0 || s.clock.open >= len(s.turns) {
		return nil
	}
	return &s.turns[s.clock.open]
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

// Cost is what u costs at rates, in US dollars, at the tier its prompt size
// falls in. The input sent fresh is the input less what was read from or
// written to the cache.
func Cost(u models.Usage, rates contract.Rates) float64 {
	rates = TierOf(rates, u.InputTokens)
	cached := u.CacheReadTokens + u.CacheWriteTokens
	fresh := uint64(0)
	if u.InputTokens > cached {
		fresh = u.InputTokens - cached
	}
	return (float64(fresh)*rates.Input + float64(u.CacheReadTokens)*rates.CacheRead +
		float64(u.CacheWriteTokens)*rates.CacheWrite + float64(u.OutputTokens)*rates.Output) / perMillion
}

// TierOf is the rates of a request whose prompt holds prompt tokens: those
// of the largest tier the prompt is larger than, else the base rates.
func TierOf(rates contract.Rates, prompt uint64) contract.Rates {
	out, above := rates, 0
	for _, t := range rates.Tiers {
		if prompt > uint64(max(t.AboveTokens, 0)) && t.AboveTokens >= above {
			above = t.AboveTokens
			out = contract.Rates{Input: t.Input, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Output: t.Output}
		}
	}
	return out
}
