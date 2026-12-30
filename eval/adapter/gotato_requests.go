package adapter

import (
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// turnRequests follows the requests of one Turn. A reply that broke off before
// its first text has no Event of its own, and the end of the Turn says what all
// its requests used.
type turnRequests struct {
	// first is the index in Trace.Requests of the Turn's first request.
	first int
	// asked is the reply_started of the reply that has not ended, nil when none
	// is asked for.
	asked *core.ReplyStarted
	// sent is when a request is sent again, after the wait before it.
	sent time.Time
	// unanswered are the indexes of the requests whose reply has no Event.
	unanswered []int
}

// request is a request of the Turn that h names, which used usage. The Tool
// Results committed since the request before it entered with it.
func (p *parser) request(h core.Header, usage models.Usage) trace.Request {
	results := p.resultBytes
	p.resultBytes, p.turn.asked = 0, nil
	return trace.Request{
		Turn: int(h.Turn), Prompt: p.run(h.RunID), ToolResultBytes: &results,
		Usage: usageOf(usage), Parts: p.parts,
	}
}

// sentAgain takes a request that is sent again after a wait. Neither the refusal
// nor the wait is time the model took to answer. One that names no Run is the
// request for a Recap, whose time is the compaction's.
func (p *parser) sentAgain(e core.ModelRetried) {
	wait := waitOf(e)
	p.waited(wait)
	if e.RunID == "" {
		return
	}
	p.turn.sent = e.Time.Add(wait)
	if p.turn.asked == nil {
		return
	}
	// A reply that broke off keeps its own time, and the next one starts anew.
	if _, broke := p.streamed[p.turn.asked.MessageID]; !broke {
		p.starts[p.turn.asked.MessageID] = p.turn.sent
	}
}

// waited adds a wait to those of the trial.
func (p *parser) waited(wait time.Duration) {
	if wait <= 0 {
		return
	}
	seconds := wait.Seconds()
	if before := p.tr.Process.WaitedSeconds; before != nil {
		seconds += *before
	}
	p.tr.Process.WaitedSeconds = &seconds
}

// later is the later of two times.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// unanswered adds the request that waits for a reply, if one does, as one whose
// reply never comes.
func (p *parser) unanswered() {
	if p.turn.asked != nil {
		p.addUnanswered(p.turn.asked.Header)
	}
}

func (p *parser) addUnanswered(h core.Header) {
	p.turn.unanswered = append(p.turn.unanswered, len(p.tr.Requests))
	p.tr.Requests = append(p.tr.Requests, p.request(h, models.Usage{}))
}

// turnEnded gives the first request that has no reply what the Turn used beside
// its replies. A request that was sent again before any output is told of by
// that alone.
func (p *parser) turnEnded(e core.TurnEnded) {
	p.unanswered()
	rest := e.Usage
	for _, r := range p.tr.Requests[p.turn.first:] {
		if r.Usage != nil {
			rest = beside(rest, *r.Usage)
		}
	}
	used := usageOf(rest)
	if used == nil {
		return
	}
	if len(p.turn.unanswered) == 0 {
		p.addUnanswered(e.Header)
	}
	p.tr.Requests[p.turn.unanswered[0]].Usage = used
}

// beside is what all holds beside part.
func beside(all, part models.Usage) models.Usage {
	// [CONTRACT] the turn_ended of an earlier version says what the last reply used, which is less than all of them did.
	less := func(all, part uint64) uint64 { return all - min(all, part) }
	return models.Usage{
		InputTokens: less(all.InputTokens, part.InputTokens), OutputTokens: less(all.OutputTokens, part.OutputTokens),
		CacheReadTokens: less(all.CacheReadTokens, part.CacheReadTokens), CacheWriteTokens: less(all.CacheWriteTokens, part.CacheWriteTokens),
	}
}

// reply takes a reply that ended: one request, and the calls it made.
func (p *parser) reply(h core.Header, m models.Message, ended bool) {
	r := p.request(h, m.Usage)
	text := models.TextOf(m)
	r.EmptyReply = ended && strings.TrimSpace(text) == "" && len(m.ToolCalls) == 0
	if start, ok := p.starts[m.ID]; ok {
		r.DurationMS = millisBetween(start, h.Time)
		if first, ok := p.streamed[m.ID]; ok {
			r.FirstTokenMS = millisBetween(start, first)
		}
	}
	p.tr.Requests = append(p.tr.Requests, r)
	for _, c := range m.ToolCalls {
		p.calls[c.ID] = len(p.tr.Calls)
		p.tr.Calls = append(p.tr.Calls, trace.Call{
			ID: string(c.ID), Tool: c.ToolID, Turn: int(h.Turn), Request: len(p.tr.Requests),
			Arguments: string(c.Arguments), ArgumentBytes: len(c.Arguments),
		})
	}
	if text != "" {
		p.tr.Final.Text = text
	}
}

// stream takes a piece of the reply id, sent at a time.
func (p *parser) stream(id models.MessageID, at time.Time) {
	if _, seen := p.streamed[id]; !seen {
		p.streamed[id] = at
	}
}

// usageOf is u in the trace's form, without the total, which is a sum of the
// others. It is nil for a request that named no tokens, such as one whose reply
// was cut off.
func usageOf(u models.Usage) *models.Usage {
	u.TotalTokens = 0
	if u == (models.Usage{}) {
		return nil
	}
	return &u
}

// partsOf is the parts of a context_built in the trace's form, each with
// its group.
func partsOf(parts []core.ContextPart) []trace.Part {
	if len(parts) == 0 {
		return nil
	}
	out := make([]trace.Part, len(parts))
	for i, part := range parts {
		out[i] = trace.Part{Group: trace.Group(part.Kind.Group()), Kind: string(part.Kind), Name: part.Name, Tokens: part.Tokens}
	}
	return out
}
