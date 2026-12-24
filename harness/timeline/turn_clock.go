package timeline

import (
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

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
	// cut is what the last reply used when it broke off, and void what the
	// replies of the Turn used that another one replaced.
	cut, void models.Usage
}

func (c *turnClock) startReply(t *TurnUsage, at time.Time) {
	// A retried call starts its timing again.
	c.replyAt, c.heard = at, false
	c.live = LiveSpeed{Active: true}
	c.void, c.cut = c.void.Add(c.cut), models.Usage{}
	if t != nil {
		t.StartedAt, t.FirstToken, t.ReplyElapsed = at, 0, 0
	}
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
	// The tokens of a Turn with a void reply are those of two calls, so its speed is not known.
	if t != nil && c.void == (models.Usage{}) && !c.replyAt.IsZero() && e.Time.After(c.replyAt) {
		t.ReplyElapsed = e.Time.Sub(c.replyAt)
	}
}

// cutOff ends the live part of a reply that broke off.
func (c *turnClock) cutOff(e core.ReplyCutOff) { c.live, c.cut = LiveSpeed{}, e.Message.Usage }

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
