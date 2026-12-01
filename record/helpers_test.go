package record_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/record"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/store"
	"github.com/jinhuang712/gotato/testkit"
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

// commit stores m as committed minute minutes after 10:00 UTC.
func (f *fixture) commit(m core.Message, minute int) core.Message {
	f.t.Helper()
	f.n++
	if m.ID == "" {
		m.ID = core.MessageID(fmt.Sprintf("m%02d", f.n))
	}
	if err := f.writer.Append(m); err != nil {
		f.t.Fatal(err)
	}
	header := gotato.Header{Time: f.base.Add(time.Duration(minute) * time.Minute), RunID: m.RunID}
	if _, err := f.writer.Write(f.ctx, []gotato.Event{gotato.MessageCommitted{Header: header, Message: m, Source: gotato.MessageSourcePrompt}}); err != nil {
		f.t.Fatal(err)
	}
	return m
}

func (f *fixture) user(run, text string, minute int) core.Message {
	m := core.UserMessage(text)
	m.RunID = core.RunID(run)
	return f.commit(m, minute)
}

func (f *fixture) reply(run, text string, minute int) core.Message {
	m := core.AssistantMessage(text)
	m.RunID = core.RunID(run)
	m.StopReason = core.StopReasonEndTurn
	return f.commit(m, minute)
}

// calls commits an assistant Message of one Turn that calls the tools, each
// given as "id tool arguments", and commits one result per call.
func (f *fixture) calls(run, text string, minute int, statuses map[string]core.ToolResultStatus, calls ...string) {
	f.t.Helper()
	m := core.Message{Role: core.RoleAssistant, RunID: core.RunID(run), StopReason: core.StopReasonToolCalls,
		Parts: []core.ContentPart{{Kind: core.ContentKindReasoning, Text: "THINKING-" + run}}}
	if text != "" {
		m.Parts = append(m.Parts, core.ContentPart{Kind: core.ContentKindText, Text: text})
	}
	for _, spec := range calls {
		fields := strings.SplitN(spec, " ", 3)
		m.ToolCalls = append(m.ToolCalls, core.ToolCall{ID: core.ToolCallID(fields[0]), ToolID: fields[1], Arguments: []byte(fields[2])})
	}
	f.commit(m, minute)
	for _, call := range m.ToolCalls {
		status := core.ToolResultStatusOK
		if s, ok := statuses[string(call.ID)]; ok {
			status = s
		}
		result := core.Message{Role: core.RoleToolResult, RunID: core.RunID(run),
			ToolResult: &core.ToolResult{CallID: call.ID, Status: status},
			Parts:      []core.ContentPart{{Kind: core.ContentKindText, Text: "TOOLRESULT-" + string(call.ID)}}}
		f.commit(result, minute)
	}
}

func (f *fixture) load(id string) {
	f.t.Helper()
	if _, err := f.writer.Write(f.ctx, []gotato.Event{gotato.ToolLoaded{Time: f.base, ToolID: id, Why: gotato.ToolLoadedWhyNames}}); err != nil {
		f.t.Fatal(err)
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
	f.calls("r1", "let me look", 2, map[string]core.ToolResultStatus{"c2": core.ToolResultStatusFailed},
		`c1 payments.get_batch {"batch_id":"B-1"}`, `c2 logs.query {"order":"O-1"}`)
	f.reply("r1", "3 of 412 failed.", 5)
	f.user("r2", "Retry O-1", 40)
	f.calls("r2", "", 40, nil, `c3 payments.retry {"order":"O-1"}`)
	f.reply("r2", "O-1 went through.", 41)
	f.user("r3", "thanks", 50)
	f.reply("r3", "welcome", 51)
}

// dump writes Messages as text, one block per Message and Part.
func dump(messages []core.Message) string {
	var b strings.Builder
	for _, m := range messages {
		b.WriteString("[" + string(m.Role) + "]\n")
		for _, part := range m.Parts {
			b.WriteString(part.Text + "\n")
		}
	}
	return b.String()
}

func mustCompact(t *testing.T, rec *record.Record, c record.Compactor, cfg record.CompactConfig, opts ...record.CompactOption) record.Result {
	t.Helper()
	result, err := record.Compact(context.Background(), rec, c, cfg, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return result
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
		total += record.EstimateTokens(segment.Messages)
	}
	return total
}

func encode(t *testing.T, messages []core.Message) string {
	t.Helper()
	encoded, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// whyOf lists why each compaction of the Record ran, in order.
func whyOf(rcd *record.Record) []gotato.CompactionWhy {
	var out []gotato.CompactionWhy
	for _, event := range rcd.Events() {
		if ended, ok := event.(gotato.CompactionEnded); ok {
			out = append(out, ended.Why)
		}
	}
	return out
}

func (l *live) must(model core.Model, prompt string) {
	l.t.Helper()
	if result, err := l.run(model, prompt, "ok"); err != nil || result.Status != gotato.RunStatusCompleted {
		l.t.Fatalf("%q: %+v, %v", prompt, result, err)
	}
}

// run plays one prompt with model and a tool that returns result.
func (l *live) run(model core.Model, prompt, result string) (gotato.RunResult, error) {
	l.t.Helper()
	agent, err := gotato.NewSession(context.Background(), gotato.WithModel(model), gotato.WithTranscript(l.writer),
		gotato.WithTools(testkit.NewFakeTool("demo.read", result)), gotato.WithExtension(l.auto))
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	return agent.Prompt(context.Background(), core.UserMessage(prompt))
}

func newLive(t *testing.T, compactor record.Compactor) *live {
	t.Helper()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(context.Background(), st, record.New(record.WithID("long")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	return &live{t: t, store: st, writer: writer, auto: record.AutoCompact(writer.Record(), compactor)}
}

// live is a stored Session whose Runs a test plays one after another.
type live struct {
	t      *testing.T
	store  store.Records
	writer *store.Writer
	auto   *record.AutoCompactor
}

func answering(text string) testkit.Script {
	script := testkit.Text(text)
	script[len(script)-1].Usage = core.Usage{InputTokens: 100, OutputTokens: 10}
	return script
}

func (m *stepModel) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

func (m *stepModel) Stream(ctx context.Context, request core.ModelRequest) (core.ModelStream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	request.Messages = append([]core.Message(nil), request.Messages...)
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
func (m *stepModel) Config() core.ModelConfig { return core.ModelConfig{} }

// stepModel answers each call from steps: a refusal, or a Script. It records
// the requests it received.
type stepModel struct {
	mu       sync.Mutex
	steps    []any
	requests []core.ModelRequest
}

func (refusal) ContextOverflow() bool { return true }

func (refusal) Error() string { return "refused: the prompt is too long" }

// refusal is how a provider says a request is longer than its window.
type refusal struct{}

// toolConversation builds: user, assistant(tool_call), tool_result, assistant,
// user, assistant — six Messages with a tool exchange in the middle.
func toolConversation() []core.Message {
	call := core.AssistantMessage("")
	call.ToolCalls = []core.ToolCall{{ID: "c1", ToolID: "t", Arguments: []byte(`{}`)}}
	call.StopReason = core.StopReasonToolCalls
	result := core.Message{Role: core.RoleToolResult, ToolResult: &core.ToolResult{CallID: "c1", Status: core.ToolResultStatusOK}, Parts: []core.ContentPart{{Kind: core.ContentKindText, Text: "r"}}}
	messages := []core.Message{
		core.UserMessage("u1"), call, result, core.AssistantMessage("a1"),
		core.UserMessage("u2"), core.AssistantMessage("a2"),
	}
	for i := range messages {
		messages[i].ID = core.MessageID("m" + string(rune('1'+i)))
	}
	return messages
}

func (m errModel) Stream(context.Context, core.ModelRequest) (core.ModelStream, error) {
	return nil, m.err
}

// Config states nothing: no window, no retention, no sampling.
func (m errModel) Config() core.ModelConfig { return core.ModelConfig{} }

type errModel struct{ err error }

// mergeConfig is what a test says about one merge: the budget, the ceiling in
// force, the writer, the reason and the time zone.
type mergeConfig struct {
	BudgetTokens  int
	CeilingTokens int
	Recap         record.RecapWriter
	Why           gotato.CompactionWhy
	Location      *time.Location
}

func mergeOldest(ctx context.Context, store record.SegmentStore, cfg mergeConfig) (record.MergeResult, error) {
	compactor := record.Compactor{CeilingTokens: cfg.CeilingTokens, Location: cfg.Location, Recap: cfg.Recap}
	return record.MergeOldest(ctx, store, compactor, cfg.BudgetTokens, cfg.Why)
}

func mustMerge(t *testing.T, rec *record.Record, cfg mergeConfig) record.MergeResult {
	t.Helper()
	result, err := mergeOldest(context.Background(), rec, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func sizes(segments []gotato.Segment) (out []int, total int) {
	for _, segment := range segments {
		n := record.EstimateTokens(segment.Messages)
		out = append(out, n)
		total += n
	}
	return out, total
}

// segmentsFixture commits n Runs, each a question and an answer of about 450
// tokens together, and closes each into a Segment of its own without ever
// merging, then commits a Message that stays in the tail.
func segmentsFixture(t *testing.T, n int, recap record.RecapWriter) *fixture {
	t.Helper()
	f := newFixture(t)
	for i := 1; i <= n; i++ {
		run := fmt.Sprintf("r%d", i)
		f.user(run, fmt.Sprintf("question %d: %s", i, strings.Repeat("x", 800)), i*10)
		f.reply(run, fmt.Sprintf("answer %d: %s", i, strings.Repeat("y", 800)), i*10+1)
		if result := mustCompact(t, f.rec, record.Compactor{SegmentBudgetTokens: 1 << 30, Cut: record.TailBudget{TailTokens: 1}, Recap: recap}, record.CompactConfig{}, record.WithRecapContext(f.contextOf(nil))); !result.Replaced {
			t.Fatalf("Segment %d was not closed: %+v", i, result)
		}
	}
	f.user("tail", "the message that stays in the tail", 500)
	return f
}

const goodRecap = "## What happened\n- looked at batch B-1; retried O-1\n## Key facts\n- B-1: 412 charges, 3 failed\n## Open items\n"

// readBackOf is the ReadBack of record over log, with a page of page bytes (0
// is the default).
func readBackOf(rcd *record.Record, log record.EntryLog, page int) record.ReadBack {
	return record.ReadBack{Originals: record.OriginalsOf(rcd, log), PageSize: page}
}

// resultToolOf and segmentToolOf are read_result and read_segment of record.
func resultToolOf(rcd *record.Record, log record.EntryLog, page int) core.Tool {
	return record.ResultTool(readBackOf(rcd, log, page))
}

func segmentToolOf(rcd *record.Record, log record.EntryLog, page int) core.Tool {
	return record.SegmentTool(readBackOf(rcd, log, page))
}

func idMessage(id, role, text string) core.Message {
	message := core.UserMessage(text)
	if role == "assistant" {
		message = core.AssistantMessage(text)
	}
	message.ID = core.MessageID(id)
	return message
}

func rendered(number int, texts ...string) gotato.Segment {
	segment := gotato.Segment{Number: number, From: time.Date(2026, 10, 24, 9, 0, 0, 0, time.UTC), To: time.Date(2026, 10, 24, 10, 0, 0, 0, time.UTC)}
	for i, text := range texts {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		segment.Messages = append(segment.Messages, idMessage("seg"+string(rune('0'+number))+"-"+string(rune('a'+i)), role, text))
	}
	segment.Recap = "## What happened\n- " + texts[0]
	return segment
}

func segmentStores(t *testing.T) map[string]store.Records {
	t.Helper()
	files, err := store.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return map[string]store.Records{"memory": store.NewMemoryStore(), "file": files}
}
