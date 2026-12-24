package compaction_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// fixture is a stored Record that a test fills with Messages, each committed
// at a time, as a Run's Session would.
type fixture struct {
	t      *testing.T
	ctx    context.Context
	store  store.Records
	writer *store.Writer
	rec    *record.Record
	base   time.Time
	n      int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, ctx: context.Background(), store: store.NewMemoryStore(), base: time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)}
	f.rec = record.New(record.WithID("fx"))
	writer, err := store.CreateWriter(f.ctx, f.store, f.rec, "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	f.writer = writer
	return f
}

// textParts is content of one text.
func textParts(text string) []models.ContentPart {
	return []models.ContentPart{{Kind: models.ContentKindText, Text: text}}
}

// commit stores m as committed minute minutes after 10:00 UTC.
func (f *fixture) commit(m models.Message, minute int) models.Message {
	f.t.Helper()
	f.n++
	if m.ID == "" {
		m.ID = models.MessageID(fmt.Sprintf("m%02d", f.n))
	}
	if err := f.writer.Append(m); err != nil {
		f.t.Fatal(err)
	}
	header := core.Header{Time: f.base.Add(time.Duration(minute) * time.Minute), RunID: m.RunID}
	if _, err := f.writer.Write(f.ctx, []core.Event{core.MessageCommitted{Header: header, Message: m, Source: core.MessageSourcePrompt}}); err != nil {
		f.t.Fatal(err)
	}
	return m
}

func (f *fixture) user(run, text string, minute int) models.Message {
	m := models.UserMessage(text)
	m.RunID = models.RunID(run)
	return f.commit(m, minute)
}

func (f *fixture) reply(run, text string, minute int) {
	m := models.AssistantMessage(text)
	m.RunID = models.RunID(run)
	m.StopReason = models.StopReasonEndTurn
	f.commit(m, minute)
}

// calls commits an assistant Message of one Turn that calls the tools, each
// given as "id tool arguments", and commits one result per call.
func (f *fixture) calls(run, text string, minute int, statuses map[string]models.ToolResultStatus, calls ...string) {
	f.t.Helper()
	m := models.Message{Role: models.RoleAssistant, RunID: models.RunID(run), StopReason: models.StopReasonToolCalls,
		Parts: []models.ContentPart{{Kind: models.ContentKindReasoning, Text: "THINKING-" + run}}}
	if text != "" {
		m.Parts = append(m.Parts, models.ContentPart{Kind: models.ContentKindText, Text: text})
	}
	for _, spec := range calls {
		fields := strings.SplitN(spec, " ", 3)
		m.ToolCalls = append(m.ToolCalls, models.ToolCall{ID: models.ToolCallID(fields[0]), ToolID: fields[1], Arguments: []byte(fields[2])})
	}
	f.commit(m, minute)
	for _, call := range m.ToolCalls {
		status := models.ToolResultStatusOK
		if s, ok := statuses[string(call.ID)]; ok {
			status = s
		}
		result := models.Message{Role: models.RoleToolResult, RunID: models.RunID(run),
			ToolResult: &models.ToolResult{CallID: call.ID, Status: status},
			Parts:      []models.ContentPart{{Kind: models.ContentKindText, Text: "TOOLRESULT-" + string(call.ID)}}}
		f.commit(result, minute)
	}
}

// reload opens the Record as another instance would, from the store.
func (f *fixture) reload() *record.Record {
	f.t.Helper()
	if err := f.writer.Flush(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	rec, err := store.View(f.ctx, f.store, f.rec.ID())
	if err != nil {
		f.t.Fatal(err)
	}
	return rec
}

// threeRuns commits the conversation of the payments example in three Runs:
// the first two are closed by a default compaction, the third is its tail.
func threeRuns(f *fixture) {
	f.user("r1", "Some charges in last night's batch failed. Why?", 1)
	f.calls("r1", "let me look", 2, map[string]models.ToolResultStatus{"c2": models.ToolResultStatusFailed},
		`c1 payments.get_batch {"batch_id":"B-1"}`, `c2 logs.query {"order":"O-1"}`)
	f.reply("r1", "3 of 412 failed.", 5)
	f.user("r2", "Retry O-1", 40)
	f.calls("r2", "", 40, nil, `c3 payments.retry {"order":"O-1"}`)
	f.reply("r2", "O-1 went through.", 41)
	f.user("r3", "thanks", 50)
	f.reply("r3", "welcome", 51)
}

// dump writes Messages as text, one block per Message and Part.
func dump(messages []models.Message) string {
	var b strings.Builder
	for _, m := range messages {
		b.WriteString("[" + string(m.Role) + "]\n")
		for _, part := range m.Parts {
			b.WriteString(part.Text + "\n")
		}
	}
	return b.String()
}

func mustCompact(t *testing.T, rec *record.Record, c compaction.Compactor, cfg compaction.CompactConfig, opts ...compaction.CompactOption) compaction.Result {
	t.Helper()
	result, err := compaction.Compact(context.Background(), rec, c, cfg, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// live is a stored Session whose Runs a test plays one after another.
type live struct {
	t      *testing.T
	store  store.Records
	writer *store.Writer
	auto   *compaction.AutoCompactor
}

func newLive(t *testing.T, compactor compaction.Compactor) *live {
	t.Helper()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(context.Background(), st, record.New(record.WithID("long")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	return &live{t: t, store: st, writer: writer, auto: compaction.AutoCompact(writer.Record(), compactor)}
}

func (l *live) must(model models.Model, prompt string) {
	l.t.Helper()
	if result, err := l.run(model, prompt, "ok"); err != nil || result.Status != core.RunStatusCompleted {
		l.t.Fatalf("%q: %+v, %v", prompt, result, err)
	}
}

// run plays one prompt with model and a tool that returns result.
func (l *live) run(model models.Model, prompt, result string) (core.RunResult, error) {
	l.t.Helper()
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(l.writer),
		core.WithTools(testkit.NewFakeTool("demo.read", result)), core.WithExtension(l.auto))
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	return agent.Prompt(context.Background(), models.UserMessage(prompt))
}

func (l *live) merged() bool {
	segments := l.writer.Record().Segments()
	return len(segments) > 0 && len(segments[0].Merged) > 0
}

func (l *live) segmentCount() int { return len(l.writer.Record().Segments()) }

// segmentTokens is what the Segments of the Context hold.
func (l *live) segmentTokens() int {
	total := 0
	for _, segment := range l.writer.Record().Segments() {
		total += compaction.EstimateTokens(segment.Messages)
	}
	return total
}

func encode(t *testing.T, messages []models.Message) string {
	t.Helper()
	encoded, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// whyOf lists why each compaction of the Record ran, in order.
func whyOf(rcd *record.Record) []core.CompactionWhy {
	var out []core.CompactionWhy
	for _, event := range rcd.Events() {
		if ended, ok := event.(core.CompactionEnded); ok {
			out = append(out, ended.Why)
		}
	}
	return out
}

// stepModel answers each call from steps: a refusal, or a Script. It records
// the requests it received.
type stepModel struct {
	mu       sync.Mutex
	steps    []any
	requests []models.ModelRequest
}

func (m *stepModel) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	request.Messages = append([]models.Message(nil), request.Messages...)
	m.requests = append(m.requests, request)
	index := len(m.requests) - 1
	if index >= len(m.steps) {
		return nil, errors.New("stepModel: no step left")
	}
	if err, ok := m.steps[index].(error); ok {
		return nil, err
	}
	return testkit.NewFakeModel(m.steps[index].(testkit.Script)).Stream(ctx, request)
}

// Config states nothing: no window, no retention, no sampling.
func (m *stepModel) Config() models.ModelConfig { return models.ModelConfig{} }

func (m *stepModel) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

// refusal is how a provider says a request is longer than its window.
type refusal struct{}

func (refusal) Error() string { return "refused: the prompt is too long" }

func (refusal) ContextOverflow() bool { return true }

type errModel struct{ err error }

func (m errModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return nil, m.err
}

// Config states nothing: no window, no retention, no sampling.
func (m errModel) Config() models.ModelConfig { return models.ModelConfig{} }

func answering(text string) testkit.Script {
	script := testkit.Text(text)
	script[len(script)-1].Usage = models.Usage{InputTokens: 100, OutputTokens: 10}
	return script
}

// toolConversation builds: user, assistant(tool_call), tool_result, assistant,
// user, assistant — six Messages with a tool exchange in the middle.
func toolConversation() []models.Message {
	call := models.AssistantMessage("")
	call.ToolCalls = []models.ToolCall{{ID: "c1", ToolID: "t", Arguments: []byte(`{}`)}}
	call.StopReason = models.StopReasonToolCalls
	result := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "r"}}}
	messages := []models.Message{
		models.UserMessage("u1"), call, result, models.AssistantMessage("a1"),
		models.UserMessage("u2"), models.AssistantMessage("a2"),
	}
	for i := range messages {
		messages[i].ID = models.MessageID("m" + string(rune('1'+i)))
	}
	return messages
}

// mergeConfig is what a test says about one merge: the budget, the ceiling in
// force, the writer, the reason and the time zone.
type mergeConfig struct {
	BudgetTokens  int
	CeilingTokens int
	Recap         compaction.RecapWriter
	Why           core.CompactionWhy
	Location      *time.Location
	CacheKey      string
}

func mergeOldest(ctx context.Context, store compaction.SegmentStore, cfg mergeConfig) (compaction.MergeResult, error) {
	compactor := compaction.Compactor{CeilingTokens: cfg.CeilingTokens, Location: cfg.Location, Recap: cfg.Recap}
	return compaction.MergeOldest(ctx, store, compactor, cfg.BudgetTokens, compaction.MergeAsk{Why: cfg.Why, CacheKey: cfg.CacheKey})
}

func mustMerge(t *testing.T, rec *record.Record, cfg mergeConfig) compaction.MergeResult {
	t.Helper()
	result, err := mergeOldest(context.Background(), rec, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func sizes(segments []core.Segment) (out []int, total int) {
	for _, segment := range segments {
		n := compaction.EstimateTokens(segment.Messages)
		out = append(out, n)
		total += n
	}
	return out, total
}

// ownSegment closes all but the last Message into a Segment of its own and
// never merges. recap may be nil.
func ownSegment(recap compaction.RecapWriter) compaction.Compactor {
	return compaction.Compactor{SegmentBudgetTokens: 1 << 30, Cut: compaction.TailBudget{TailTokens: 1}, Recap: recap}
}

// repliesReporting makes replies of one text that stop for a reason and report
// usage.
func repliesReporting(usage models.Usage) func(string, models.StopReason) testkit.Script {
	return func(reply string, stop models.StopReason) testkit.Script {
		return testkit.Script{{Kind: models.ModelEventKindTextDelta, Text: reply}, {Kind: models.ModelEventKindDone, StopReason: stop, Usage: usage}}
	}
}

// recapThenCall is a good Recap that goes on to call a Tool.
func recapThenCall(usage models.Usage) testkit.Script {
	call := models.ToolCall{ID: "x", ToolID: "payments.get_batch", Arguments: []byte(`{}`)}
	return testkit.Script{
		{Kind: models.ModelEventKindTextDelta, Text: goodRecap},
		{Kind: models.ModelEventKindToolCall, ToolCall: &call},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls, Usage: usage},
	}
}

// segmentsFixture commits n Runs, each a question and an answer of about 450
// tokens together, and closes each into a Segment of its own without ever
// merging, then commits a Message that stays in the tail.
func segmentsFixture(t *testing.T, n int, recap compaction.RecapWriter) *fixture {
	t.Helper()
	f := newFixture(t)
	for i := 1; i <= n; i++ {
		run := fmt.Sprintf("r%d", i)
		f.user(run, fmt.Sprintf("question %d: %s", i, strings.Repeat("x", 800)), i*10)
		f.reply(run, fmt.Sprintf("answer %d: %s", i, strings.Repeat("y", 800)), i*10+1)
		if result := f.compact(ownSegment(recap)); !result.Replaced {
			t.Fatalf("Segment %d was not closed: %+v", i, result)
		}
	}
	f.user("tail", "the message that stays in the tail", 500)
	return f
}

const goodRecap = "## What happened\n- looked at batch B-1; retried O-1\n## Key facts\n- B-1: 412 charges, 3 failed\n## Open items\n"

// readBackOf is the ReadBack of record over log, with a page of page bytes (0
// is the default).
func readBackOf(rcd *record.Record, log compaction.EntryLog, page int) compaction.ReadBack {
	return compaction.ReadBack{Originals: compaction.OriginalsOf(rcd, log), PageSize: page}
}

// resultToolOf and segmentToolOf are read_result and read_segment of record.
func resultToolOf(rcd *record.Record, log compaction.EntryLog, page int) models.Tool {
	return compaction.ResultTool(readBackOf(rcd, log, page))
}

func segmentToolOf(rcd *record.Record, log compaction.EntryLog, page int) models.Tool {
	return compaction.SegmentTool(readBackOf(rcd, log, page))
}
