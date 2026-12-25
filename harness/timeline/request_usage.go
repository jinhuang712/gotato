package timeline

import (
	"cmp"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// RequestUsage follows the last request of a Turn to the model: whether it goes
// out again, and what it used, whose input is the size of the Context as the
// provider counted it. The end of a Turn says what all its requests used together
// (core.TurnEnded), so it is asked only where the Turn had one request and no
// reply told.
type RequestUsage struct {
	used models.Usage
	// again says the request under way was sent more than once.
	again bool
	// goesAgain says the request under way was refused, or its reply cut off, and
	// goes out again after a wait. It holds until the model says something.
	goesAgain bool
}

// Apply folds one Event.
func (r *RequestUsage) Apply(event core.Event) {
	switch e := event.(type) {
	case core.TurnStarted, core.ContextBuilt:
		*r = RequestUsage{}
	case core.ModelRetried:
		// One that names no Run is of the request for a Recap.
		if e.RunID != "" {
			r.again, r.goesAgain = true, e.WaitMS > 0
		}
	case core.TextDelta, core.ReasoningDelta, core.ToolCallOpened, core.ReplyPartKept:
		r.goesAgain = false
	case core.ReplyEnded:
		r.used, r.goesAgain = cmp.Or(e.Message.Usage, r.used), false
	case core.ReplyCutOff:
		r.used = cmp.Or(e.Message.Usage, r.used)
	case core.TurnEnded:
		// A reply that was interrupted before its first text has no Event of its own.
		if !r.again {
			r.used = cmp.Or(r.used, e.Usage)
		}
	}
}

// Used is what the last request used, as far as the Events tell.
func (r *RequestUsage) Used() models.Usage { return r.used }
