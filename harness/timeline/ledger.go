package timeline

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// RequestOrigin identifies the conversation inputs associated with a request.
type RequestOrigin struct {
	// Prompt is the user-visible text newly committed before the request.
	Prompt string
	// ToolID is the first visible tool whose result was committed before the
	// request, or the first reported tool when none had a visible item.
	ToolID string
	// Subject is the selected tool's existing file or skill summary, when present.
	Subject string
	// Recap is the purpose the model supplied on this tool call.
	Recap string
	// ToolResults counts the tool results newly committed before the request.
	ToolResults int
	// Segment is the segment the compaction closed or merged, or zero if unknown.
	Segment int
}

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
	// ReplyElapsed is the time from ReplyStarted to ReplyEnded, excluding tools.
	// Zero is not known.
	ReplyElapsed time.Duration `json:"reply_elapsed_ns,omitempty"`
	// Elapsed is how long the whole Turn took, tools included.
	Elapsed time.Duration `json:"elapsed_ns,omitempty"`
	// StartedAt is when the model call last started (reply_started), so a
	// retried call counts from its last start; for the request of a
	// compaction it is when the compaction ended or failed. Zero is not known.
	StartedAt time.Time `json:"started_at,omitzero"`
	// Compacted says a compaction ended since the Turn before, whether or not
	// a model wrote its Recap. It is false on the request of a compaction.
	Compacted bool `json:"compacted,omitempty"`
	// Request is the estimated size of the request. Nil is not known: a Record
	// written before the parts of a request were kept has none. The value is
	// never changed once set, so rows compare by it.
	Request *RequestTokens `json:"request,omitempty"`
	// Failed reports whether this row is for a failed or canceled compaction request.
	Failed bool `json:"failed,omitempty"`
	// Cause is the failure code when Failed is true.
	Cause models.ErrorCode `json:"cause,omitempty"`
	// Origin is the display context for the request.
	Origin RequestOrigin `json:"-"`
}

// LiveSpeed captures streaming timing for the reply currently in flight.
type LiveSpeed struct {
	// Active reports whether a reply is in flight.
	Active bool
	// FirstToken is the time from ReplyStarted to the first output, if known.
	FirstToken time.Duration
	// FirstAt is the time of the first nonempty text or reasoning delta.
	FirstAt time.Time
	// LastAt is the time of the latest nonempty text or reasoning delta.
	LastAt time.Time
	// Bytes counts the text and reasoning bytes received in live deltas.
	Bytes int
}

// RequestTokens is a request's estimated tokens, as its context_built Event
// gives them.
type RequestTokens struct {
	// Total is the whole request.
	Total int `json:"total"`
	// Setup is the instruction and the definitions of the Tools together.
	Setup int `json:"setup,omitempty"`
	// User is the person's messages.
	User int `json:"user,omitempty"`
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
		case core.ContextPartKindUser:
			r.User += p.Tokens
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
	live    LiveSpeed
	// calls is the committed reply's batch, before its results arrive.
	calls []models.ToolCall
}

// LiveSpeed returns the streaming timing of the reply in flight.
func (s *State) LiveSpeed() LiveSpeed { return s.clock.live }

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
	case core.RunStarted, core.SessionRewound:
		s.nextOrigin = RequestOrigin{}
		return false
	case core.TurnStarted:
		var origin RequestOrigin
		if e.RunID == s.run.ID {
			origin = s.nextOrigin
		}
		s.nextOrigin = RequestOrigin{}
		s.clock = turnClock{open: len(s.requests)}
		s.turns++
		s.requests = append(s.requests, TurnUsage{Number: s.turns, Run: e.RunID, Turn: e.Turn, Compacted: s.compacted, Origin: origin})
		s.compacted = false
	case core.ReplyStarted:
		s.clock.startReply(s.openTurn(), e.Time)
	case core.TextDelta, core.ReasoningDelta, core.ReplyPartKept:
		s.clock.piece(s.openTurn(), e)
	case core.ReplyEnded:
		s.clock.calls = e.Message.ToolCalls
		s.answered(e.Model)
		s.clock.finishReply(s.openTurn(), e)
	case core.ReplyCutOff:
		s.clock.live = LiveSpeed{}
	case core.CompactionStarted:
		s.clock.live = LiveSpeed{}
	case core.CompactionFailed:
		s.recapUsed(recapRecord{
			run: compactionRun(e.RunID, s.run), at: e.Time, usage: e.RecapUsage,
			elapsed: elapsedMS(e.ElapsedMS), failed: true, cause: e.Cause,
		})
	case core.TurnEnded:
		if t := s.openTurn(); t != nil {
			t.Usage, t.Elapsed = e.Usage, elapsedMS(e.ElapsedMS)
		}
		s.clock = turnClock{open: -1}
	case core.RunEnded:
		s.clock = turnClock{open: -1}
		s.nextOrigin = RequestOrigin{}
	default:
		return false
	}
	return true
}

func compactionRun(runID models.RunID, run Run) models.RunID {
	// [CONTRACT] the compactor can emit a Session-scoped event during a Run.
	if runID == "" && run.Running {
		return run.ID
	}
	return runID
}

func (c *turnClock) startReply(t *TurnUsage, at time.Time) {
	// A retried call starts its timing again.
	c.replyAt, c.heard = at, false
	c.live = LiveSpeed{Active: true}
	if t != nil {
		t.StartedAt, t.FirstToken, t.ReplyElapsed = at, 0, 0
	}
}

// answered names the model that answered the Turn in flight. The requests of
// the compactions made for that Turn went to the same model: the Run's.
func (s *State) answered(model string) {
	t := s.openTurn()
	if t == nil || model == "" {
		return
	}
	t.Model = model
	for i := s.clock.open - 1; i >= 0; i-- {
		row := &s.requests[i]
		if row.Run != t.Run || (row.Number != 0 && row.Model != "") {
			break
		}
		if row.Number == 0 {
			row.Model = model
		}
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

type recapRecord struct {
	segment      int
	run          models.RunID
	at           time.Time
	usage        *models.Usage
	elapsed      time.Duration
	replyElapsed time.Duration
	failed       bool
	cause        models.ErrorCode
}

// recapUsed adds a compaction's reported usage before the open Turn, if any.
// The last known model is used until a reply in the Run names its model.
func (s *State) recapUsed(rec recapRecord) {
	if rec.usage == nil {
		return
	}
	row := TurnUsage{
		Run: rec.run, Usage: *rec.usage, StartedAt: rec.at,
		Elapsed: rec.elapsed, ReplyElapsed: rec.replyElapsed,
		Failed: rec.failed, Cause: rec.cause, Origin: RequestOrigin{Segment: rec.segment},
	}
	for _, t := range slices.Backward(s.requests) {
		if t.Model != "" {
			row.Model = t.Model
			break
		}
	}
	if s.openTurn() == nil {
		s.requests = append(s.requests, row)
		return
	}
	s.requests = slices.Insert(s.requests, s.clock.open, row)
	s.clock.open++
}

func (c *turnClock) piece(t *TurnUsage, e core.Event) {
	switch e := e.(type) {
	case core.TextDelta:
		c.streamed(t, e.Time, len(e.Text))
	case core.ReasoningDelta:
		c.streamed(t, e.Time, len(e.Text))
	case core.ReplyPartKept:
		c.hear(t, e.Time)
	}
}

func (c *turnClock) streamed(t *TurnUsage, at time.Time, bytes int) {
	if bytes == 0 {
		return
	}
	c.hear(t, at)
	if !c.live.Active {
		return
	}
	c.live.Bytes += bytes
	if c.live.FirstAt.IsZero() {
		c.live.FirstAt = at
	}
	c.live.LastAt = at
	if t != nil {
		c.live.FirstToken = t.FirstToken
	}
}

func (c *turnClock) finishReply(t *TurnUsage, e core.ReplyEnded) {
	c.live = LiveSpeed{}
	if onlyCalls(e.Message) {
		c.hear(t, e.Time)
	}
	if t != nil && !c.replyAt.IsZero() && e.Time.After(c.replyAt) {
		t.ReplyElapsed = e.Time.Sub(c.replyAt)
	}
}

// hear times the first output of the model call in flight.
func (c *turnClock) hear(t *TurnUsage, at time.Time) {
	if t == nil || c.heard || c.replyAt.IsZero() {
		return
	}
	c.heard = true
	t.FirstToken = at.Sub(c.replyAt)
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

// DecodeDuration returns the reply time after the first token when known,
// or the full reply time when only that can be used.
func DecodeDuration(t TurnUsage) time.Duration {
	if t.FirstToken > 0 && t.ReplyElapsed > t.FirstToken {
		return t.ReplyElapsed - t.FirstToken
	}
	return max(t.ReplyElapsed, 0)
}

// Speed returns output tokens per second when both output and timing are known.
func Speed(t TurnUsage) (float64, bool) {
	if d := DecodeDuration(t); t.Usage.OutputTokens > 0 && d > 0 {
		return float64(t.Usage.OutputTokens) / d.Seconds(), true
	}
	return 0, false
}

// AverageSpeed returns output tokens per second over requests with known speeds.
func AverageSpeed(turns []TurnUsage) (float64, bool) {
	var totalOut uint64
	var totalDur time.Duration
	for _, t := range turns {
		if d := DecodeDuration(t); t.Usage.OutputTokens > 0 && d > 0 {
			totalOut += t.Usage.OutputTokens
			totalDur += d
		}
	}
	if totalDur > 0 {
		return float64(totalOut) / totalDur.Seconds(), true
	}
	return 0, false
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
