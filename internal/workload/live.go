package workload

import (
	"context"
	"crypto/rand"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
)

// LiveReport is what a task that only a real Model plays measured, call by
// call. Its tokens are the provider's count.
type LiveReport struct {
	// CostUSD is the cost of every call below and between: the Turns, which
	// TaskReport.CostUSD counts alone, and the Recaps.
	CostUSD float64 `json:"cost_usd,omitempty"`
	// AtTurn is the request at the Turns of turnsReported, in the first play.
	AtTurn []TurnCall `json:"at_turn,omitempty"`
	// AfterPause is the first request after the task's pause, one for each
	// play.
	AfterPause []ModelCall `json:"after_pause,omitempty"`
	// Compactions are the compactions of every play, in order.
	Compactions []CompactionCall `json:"compactions,omitempty"`
}

// ModelCall is what one model call used, cost and took. A request that was sent
// again is one call, which used what all its replies did.
type ModelCall struct {
	models.Usage

	CostUSD   float64 `json:"cost_usd,omitempty"`
	ElapsedMS float64 `json:"elapsed_ms"`
}

// TurnCall is the model call of one Turn, counted from the Session's first.
type TurnCall struct {
	ModelCall

	Turn int `json:"turn"`
}

// CompactionCall is one compaction, or one merge of the oldest Segments.
type CompactionCall struct {
	// AfterTurn is how many Turns the Session had played.
	AfterTurn int                `json:"after_turn"`
	Why       core.CompactionWhy `json:"why"`
	Merge     bool               `json:"merge,omitempty"`
	// Recap is the call that wrote the Recap, absent when no call reported its
	// usage. Its time is the whole compaction's, the write to the store
	// included.
	Recap *ModelCall `json:"recap,omitempty"`
	// TakenOutTokens is what the compaction took out of the Context, and so out
	// of each later request. It is Gotato's estimate (bytes ÷ 4).
	TakenOutTokens int `json:"taken_out_tokens"`
	// Error says why the compaction failed or closed nothing, or why its Recap
	// is missing.
	Error string `json:"error,omitempty"`
}

// liveCalls gathers the model calls of one play of a live task from its Events.
type liveCalls struct {
	rates       catalog.Rates
	turns       []ModelCall
	compactions []CompactionCall
	// resumed is how many Turns were played before the pause, or -1 when the
	// play had none.
	resumed int
	// replying and compacting are when the reply and the compaction at hand
	// started; replyMS is the time of the Turn's last reply, 0 when none came.
	replying, compacting time.Time
	replyMS              float64
}

func (l *liveCalls) observe(event core.Event) {
	switch e := event.(type) {
	case core.ReplyStarted:
		l.replying = e.Time
	case core.ReplyEnded:
		l.replyMS = ms(e.Time.Sub(l.replying))
	case core.TurnEnded:
		l.turns, l.replyMS = append(l.turns, l.call(e.Usage, l.replyMS)), 0
	case core.CompactionStarted:
		l.compacting = e.Time
	case core.CompactionEnded:
		l.compacted(e.Why, e.Compaction, e.Time.Sub(l.compacting))
	case core.CompactionFailed:
		l.notCompacted(e.Why, string(e.Cause))
	}
}

func (l *liveCalls) call(usage models.Usage, elapsedMS float64) ModelCall {
	return ModelCall{Usage: usage, CostUSD: l.rates.Cost(usage), ElapsedMS: elapsedMS}
}

// compacted adds a compaction that was written, which took elapsed.
func (l *liveCalls) compacted(why core.CompactionWhy, c *core.Compaction, elapsed time.Duration) {
	if c == nil {
		return
	}
	out := CompactionCall{AfterTurn: len(l.turns), Why: why, Merge: len(c.Merged) > 0, TakenOutTokens: c.TokensBefore - c.TokensAfter, Error: c.RecapError}
	if c.RecapUsage != nil {
		recap := l.call(*c.RecapUsage, ms(elapsed))
		out.Recap = &recap
	}
	l.compactions = append(l.compactions, out)
}

// notCompacted adds a compaction that failed or closed nothing.
func (l *liveCalls) notCompacted(why core.CompactionWhy, reason string) {
	l.compactions = append(l.compactions, CompactionCall{AfterTurn: len(l.turns), Why: why, Error: reason})
}

// add adds one play's calls to the report.
func (r *LiveReport) add(l *liveCalls) {
	for _, turn := range l.turns {
		r.CostUSD += turn.CostUSD
	}
	for _, c := range l.compactions {
		if c.Recap != nil {
			r.CostUSD += c.Recap.CostUSD
		}
	}
	r.Compactions = append(r.Compactions, l.compactions...)
	if l.resumed >= 0 && l.resumed < len(l.turns) {
		r.AfterPause = append(r.AfterPause, l.turns[l.resumed])
	}
}

// addAges adds the calls of one play at the Turns a report names.
func (r *LiveReport) addAges(l *liveCalls) {
	for _, turn := range turnsReported {
		if turn <= len(l.turns) {
			r.AtTurn = append(r.AtTurn, TurnCall{Turn: turn, ModelCall: l.turns[turn-1]})
		}
	}
}

// pause leaves the Session idle for task.Pause, and compacts it halfway when
// the task says so, as a Runner's idle compaction would while the provider's
// cache is warm. The driver calls the compaction itself, so the returning
// prompt never cancels it.
func (p *play) pause(ctx context.Context, runner *host.Runner, task reftasks.Task) {
	back := time.Now().Add(task.Pause)
	if task.CompactInPause {
		wait(ctx, task.Pause/2)
		started := time.Now()
		result, err := runner.Compact(ctx, p.sessionID, compaction.CompactConfig{})
		switch {
		case err != nil:
			p.fail(*runFailure(host.RunResponse{}, err))
		case !result.Replaced:
			p.live.notCompacted(core.CompactionWhyOnDemand, string(result.Reason))
		default:
			p.live.compacted(core.CompactionWhyOnDemand, result.Compaction, time.Since(started))
		}
	}
	wait(ctx, time.Until(back))
	p.live.resumed = len(p.live.turns)
}

// wait returns after d, or when ctx ends.
func wait(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// ownHistory returns history with a first Message that no other Session has. A
// provider's cache is matched from the start of a request, so without it
// another play could keep the history of this one in the cache through its
// pause.
func ownHistory(history []models.Message) []models.Message {
	if len(history) == 0 {
		return nil
	}
	own := slices.Clone(history)
	own[0] = models.UserMessage("Session " + rand.Text() + ". " + models.TextOf(history[0]))
	own[0].ID = history[0].ID
	return own
}

// taskWindowModel gives a real Model the window a task is played with.
type taskWindowModel struct {
	models.Model

	window int
}

// Config states the task's window, or the Model's own when that is smaller.
func (m taskWindowModel) Config() models.ModelConfig {
	config := m.Model.Config()
	if own := config.Facts.Window.Tokens(); own <= 0 || own > m.window {
		config.Facts.Window = models.WindowTokens(m.window)
	}
	return config
}
