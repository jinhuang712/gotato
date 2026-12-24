package adapter

import (
	"bufio"
	"cmp"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// maxLine is the longest line of Events read, as a tool result or a reply
// can be long.
const maxLine = 64 << 20

// firstLineBuffer is the size in bytes of the buffer the Events are first
// read into, which grows up to maxLine for a longer line.
const firstLineBuffer = 1 << 20

// The keys of what a spawn reports in its Tool Result, copied from
// harness/contract so that eval does not depend on the harness.
const (
	metaSessionID        = "session_id"
	metaSpawnMode        = "spawn_mode"
	metaChildModel       = "child_model"
	metaRunStatus        = "run_status"
	metaSpawnLatencyMS   = "spawn_latency_ms"
	metaChildTurns       = "child_turns"
	metaChildToolCalls   = "child_tool_calls"
	metaInputTokens      = "input_tokens"
	metaOutputTokens     = "output_tokens"
	metaCacheReadTokens  = "cache_read_tokens"
	metaCacheWriteTokens = "cache_write_tokens"
	metaChildPeakTokens  = "child_peak_tokens"
)

// parseGotatoFile reads the Events gotato printed and turns them into a
// trace.
func parseGotatoFile(path string) (trace.Trace, error) {
	events, err := readEvents(path)
	if err != nil {
		return trace.Trace{}, err
	}
	return parseGotato(events), nil
}

// readEvents reads a file of Events, one JSON line each.
func readEvents(path string) ([]core.Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("adapter: %w", err)
	}
	defer func() { _ = f.Close() }()
	var events []core.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, firstLineBuffer), maxLine)
	for sc.Scan() {
		e, err := core.UnmarshalEvent(sc.Bytes())
		// [LIMITATION] a process stopped at its limit may leave a cut last line; the Events before it still count.
		if err != nil {
			continue
		}
		events = append(events, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("adapter: read %s: %w", path, err)
	}
	return events, nil
}

// parseGotato turns the Events of the Runs of one Session, as gotato
// prints them, into a trace: a reply's end gives a request with its tokens,
// the Run it belongs to and the Tool Results that entered before it, and the
// calls with their arguments; a tool's end and its result give how each call
// ended; a compaction and a spilled Tool Result give a mark; the last Run's
// end gives the final status; and the first streamed output gives each reply's
// time to its first token.
func parseGotato(events []core.Event) trace.Trace {
	p := &parser{
		starts: map[models.MessageID]time.Time{}, streamed: map[models.MessageID]time.Time{},
		calls: map[models.ToolCallID]int{}, runs: map[models.RunID]int{},
	}
	for _, e := range events {
		p.event(e)
	}
	if p.tr.Calls == nil {
		p.tr.Calls = []trace.Call{}
	}
	if p.tr.Requests == nil {
		p.tr.Requests = []trace.Request{}
	}
	return p.tr
}

// parser builds a trace from Events.
type parser struct {
	tr trace.Trace
	// starts is when each reply was requested, by its Message.
	starts map[models.MessageID]time.Time
	// streamed is when each reply sent its first text, reasoning or tool call.
	streamed map[models.MessageID]time.Time
	// calls is the index in tr.Calls of each call.
	calls map[models.ToolCallID]int
	// runs is the number, from 1, of each Run, in the order they started.
	runs map[models.RunID]int
	// resultBytes is the size of the Tool Results committed since the last
	// request.
	resultBytes int
	// parts is the parts of the request of the Turn, from its context_built. A
	// request that is sent again, since its reply broke off, has the same.
	parts []trace.Part
	// The start supplies timing and the trigger if the terminal Event omits them.
	compactionStart core.CompactionStarted
}

// event takes one Event.
func (p *parser) event(event core.Event) {
	switch e := event.(type) {
	case core.RunStarted:
		p.run(e.RunID)
	case core.CompactionStarted:
		p.compactionStart = e
	case core.CompactionEnded:
		p.mark(p.compactionMark(e))
	case core.CompactionFailed:
		p.mark(p.compactionFailedMark(e))
	case core.ToolResultSpilled:
		p.mark(trace.Mark{Kind: trace.MarkLargeResult, Tool: e.ToolID, Bytes: e.Bytes})
	case core.TurnStarted:
		p.parts = nil
	case core.ContextBuilt:
		p.parts = partsOf(e.Parts)
	case core.ReplyStarted:
		p.starts[e.MessageID] = e.Time
	case core.TextDelta:
		p.stream(e.MessageID, e.Time)
	case core.ReasoningDelta:
		p.stream(e.MessageID, e.Time)
	case core.ToolCallOpened:
		p.stream(e.MessageID, e.Time)
	case core.ReplyEnded:
		p.reply(e.Header, e.Message)
	case core.ReplyCutOff:
		p.reply(e.Header, e.Message)
	case core.ToolEnded:
		p.toolEnded(e)
	case core.ToolResultCommitted:
		p.toolResult(e)
	case core.RunEnded:
		p.tr.Final.Status, p.tr.Final.Cause = string(e.Status), string(e.Cause)
	}
}

// compactionMark is the mark of a compaction that ended: the Segments it
// merged, its durations, and the request that wrote its Recap.
func (p *parser) compactionMark(e core.CompactionEnded) trace.Mark {
	c := e.Compaction
	if c == nil {
		return p.endCompaction(e.Why, e.Time, 0)
	}
	m := p.endCompaction(e.Why, e.Time, c.ElapsedMS)
	m.TokensBefore, m.TokensAfter = c.TokensBefore, c.TokensAfter
	m.SuggestedBudgetTokens = c.SuggestedBudgetTokens
	m.RecapError = c.RecapError
	m.Merged = len(c.Merged)
	m.Recap = recapRequest(c.RecapUsage)
	if c.RecapElapsedMS > 0 {
		m.RecapDurationMS = new(c.RecapElapsedMS)
	}
	return m
}

// compactionFailedMark is the mark of a compaction that failed: why, and the
// request that wrote the Recap it could not use.
func (p *parser) compactionFailedMark(e core.CompactionFailed) trace.Mark {
	m := p.endCompaction(e.Why, e.Time, e.ElapsedMS)
	m.Kind, m.Cause, m.Error = trace.MarkCompactionFailed, string(e.Cause), e.Error
	m.Recap = recapRequest(e.RecapUsage)
	return m
}

// endCompaction is the mark of the compaction that ended at, with its trigger
// and its duration, taken from its start where its end does not state them.
func (p *parser) endCompaction(why core.CompactionWhy, at time.Time, elapsedMS float64) trace.Mark {
	started := p.compactionStart
	p.compactionStart = core.CompactionStarted{}
	m := trace.Mark{Kind: trace.MarkCompaction, Why: string(cmp.Or(why, started.Why))}
	switch {
	case elapsedMS > 0:
		m.DurationMS = &elapsedMS
	case !started.Time.IsZero() && !at.Before(started.Time):
		m.DurationMS = millisBetween(started.Time, at)
	}
	return m
}

// recapRequest is the request that wrote a Recap, from its usage, or nil
// when there is none.
func recapRequest(u *models.Usage) *trace.Request {
	if u == nil {
		return nil
	}
	return &trace.Request{Usage: usageOf(*u)}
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

// stream takes a piece of the reply id, sent at a time.
func (p *parser) stream(id models.MessageID, at time.Time) {
	if _, seen := p.streamed[id]; !seen {
		p.streamed[id] = at
	}
}

// run is the number of the Run id, numbering it next when it is new.
func (p *parser) run(id models.RunID) int {
	n, ok := p.runs[id]
	if !ok {
		n = len(p.runs) + 1
		p.runs[id] = n
	}
	return n
}

// mark adds m before the next request.
func (p *parser) mark(m trace.Mark) {
	m.Before = len(p.tr.Requests)
	p.tr.Marks = append(p.tr.Marks, m)
}

// reply takes a reply that ended: one request, and the calls it made.
func (p *parser) reply(h core.Header, m models.Message) {
	results := p.resultBytes
	p.resultBytes = 0
	r := trace.Request{
		Turn: int(h.Turn), Prompt: p.run(h.RunID), ToolResultBytes: &results,
		Usage: usageOf(m.Usage), Parts: p.parts,
	}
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
	if text := models.TextOf(m); text != "" {
		p.tr.Final.Text = text
	}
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

// call returns the call of id, adding one of tool when no reply named it.
func (p *parser) call(id models.ToolCallID, tool string, turn models.TurnNumber) *trace.Call {
	i, ok := p.calls[id]
	if !ok {
		i = len(p.tr.Calls)
		p.calls[id] = i
		p.tr.Calls = append(p.tr.Calls, trace.Call{ID: string(id), Tool: tool, Turn: int(turn)})
	}
	return &p.tr.Calls[i]
}

// toolEnded takes how a call ended.
func (p *parser) toolEnded(e core.ToolEnded) {
	c := p.call(e.CallID, e.ToolID, e.Turn)
	c.Status, c.Code = trace.CallStatus(e.Status), string(e.Code)
	c.Executed, c.ElapsedMS = new(e.Executed), new(e.ElapsedMS)
}

// toolResult takes the result a call committed: the size of what the model
// reads back.
func (p *parser) toolResult(e core.ToolResultCommitted) {
	c := p.call(e.CallID, "", e.Turn)
	// [CONTRACT] a tool can run successfully but commit a failed result when its output is too large.
	if status := trace.CallStatus(e.Status); status != "" && status != c.Status {
		c.ExecutionStatus, c.Status = c.Status, status
		if r := e.Message.ToolResult; r != nil {
			c.Code = string(r.Code)
		}
	}
	n := resultBytes(e.Message)
	c.ResultBytes = &n
	p.resultBytes += n
	if c.Tool == trace.ToolSpawn && e.Message.ToolResult != nil {
		c.Subagent = parseSubagentUsage(e.Message.ToolResult.Metadata)
	}
}

// parseSubagentUsage reads zero-token spawn telemetry from ToolResult.Metadata,
// returning nil when no spawn fields are present.
func parseSubagentUsage(meta map[string]string) *trace.SubagentUsage {
	if len(meta) == 0 {
		return nil
	}
	u := trace.SubagentUsage{
		SessionID:        meta[metaSessionID],
		Mode:             meta[metaSpawnMode],
		Model:            meta[metaChildModel],
		Status:           meta[metaRunStatus],
		Turns:            parseMetaInt(meta[metaChildTurns]),
		ToolCalls:        parseMetaInt(meta[metaChildToolCalls]),
		InputTokens:      parseMetaUint(meta[metaInputTokens]),
		OutputTokens:     parseMetaUint(meta[metaOutputTokens]),
		CacheReadTokens:  parseMetaUint(meta[metaCacheReadTokens]),
		CacheWriteTokens: parseMetaUint(meta[metaCacheWriteTokens]),
		PeakInputTokens:  parseMetaUint(meta[metaChildPeakTokens]),
		SpawnLatencyMS:   parseMetaMS(meta[metaSpawnLatencyMS]),
	}
	if u.SessionID == "" && u.Mode == "" && u.Status == "" && u.SpawnLatencyMS == nil && !u.Reported() {
		return nil
	}
	return &u
}

// parseMetaMS is raw as milliseconds, absent when it holds none.
func parseMetaMS(raw string) *float64 {
	ms, err := strconv.ParseFloat(raw, 64)
	if err != nil || ms < 0 {
		return nil
	}
	return &ms
}

func parseMetaInt(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func parseMetaUint(raw string) uint64 {
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// resultBytes is the size of a Tool Result's content (text, JSON, and binary
// image payloads), or of its failure text when it has none.
func resultBytes(m models.Message) int {
	parts := m.Parts
	if len(parts) == 0 && m.ToolResult != nil {
		parts = m.ToolResult.Content
	}
	n := 0
	for _, part := range parts {
		switch part.Kind {
		case models.ContentKindText, models.ContentKindJSON:
			n += len(part.Text)
		case models.ContentKindImage:
			n += len(part.Data)
		}
	}
	if n == 0 && m.ToolResult != nil {
		return len(m.ToolResult.SafeError)
	}
	return n
}

// millisBetween is the time from a to b in milliseconds.
func millisBetween(a, b time.Time) *float64 {
	return new(float64(b.Sub(a)) / float64(time.Millisecond))
}
