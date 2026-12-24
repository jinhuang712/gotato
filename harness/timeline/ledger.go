package timeline

import (
	"cmp"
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

// Steers can be committed together. A file-only message contributes
// its visible mark without replacing the other messages or leaking a path.
func (o *RequestOrigin) addMessage(text string, files []contract.Attachment) {
	if text == "" {
		for _, file := range files {
			o.appendText(file.Mark())
		}
		return
	}
	o.appendText(text)
}

func (o *RequestOrigin) appendText(text string) {
	if o.Prompt != "" {
		o.Prompt += "\n" + text
	} else {
		o.Prompt = text
	}
}

// TurnUsage is what one model request of the conversation used: a Turn's, or
// the one that wrote the Recap of a compaction. A request that was sent again
// after its reply broke off counts what both replies used.
type TurnUsage struct {
	// Number counts the Turns of the conversation from 1, across its Runs. It
	// is 0 for the request of a compaction, which is not a Turn.
	Number int `json:"number"`
	// Run is empty for a compaction between two Runs.
	Run  models.RunID      `json:"run_id"`
	Turn models.TurnNumber `json:"turn"`
	// Asked is the ID of the model the request was sent to, "<provider>/<model>",
	// or "" when the Session does not say.
	Asked string `json:"-"`
	// Model is the name the provider answered under, which can carry a date or
	// be sold by other providers too. It is "" before an answer, and for the
	// request of a compaction, whose answer is not told.
	Model string       `json:"model,omitempty"`
	Usage models.Usage `json:"usage"`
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

// ModelID is what to look the model of the request up by: the one it was sent to,
// or the name it answered under where the Session does not say.
func (t TurnUsage) ModelID() string { return cmp.Or(t.Asked, t.Model) }

// IsCompaction reports whether the request wrote the Recap of a compaction, and
// was not a Turn.
func (t TurnUsage) IsCompaction() bool { return t.Number == 0 }

// end takes what the end of the Turn says. Its usage is that of all its requests:
// when the replies told of less, one was replaced with no Event of its own, and
// the speed, which is of one reply, is not known.
func (t *TurnUsage) end(e core.TurnEnded) {
	if told := t.Usage; told != (models.Usage{}) && told != e.Usage {
		t.ReplyElapsed = 0
	}
	t.Usage, t.Elapsed = e.Usage, elapsedMS(e.ElapsedMS)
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
// gives them. They tell how the request divides, and compare with one another
// alone: its size in the provider's tokens is the InputTokens of its Usage.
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
