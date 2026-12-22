package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// inspectHeight is a window so high that nothing the test reads is out of view.
const inspectHeight = 6000

// pricedModel is the model that says it answered, one of the built-in catalog.
const pricedModel = "claude-haiku-5-5"

// recapAsk starts the message that asks a model for a Recap.
const recapAsk = "Write a recap of"

// cachedModel answers as a provider with a prompt cache: a request reads what
// it shares with the request before it, and writes the rest. It keeps what it
// said each request used.
type cachedModel struct {
	*testkit.FuncModel
	mu     sync.Mutex
	before string
	used   []models.Usage
}

func newCachedModel(t *testing.T) *cachedModel {
	m := &cachedModel{}
	m.FuncModel = testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		usage := models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: m.uses(t, request), Model: pricedModel}
		return append(testkit.Script{usage}, noteReply(t, request)...), nil
	})
	return m
}

// Config states the window and the cache of the model.
func (*cachedModel) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(200_000)}}
}

// uses is what a request uses, in tokens of four bytes.
func (m *cachedModel) uses(t *testing.T, request models.ModelRequest) models.Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	// The outputs differ from each other and from every other figure of the ledger.
	const bytesPerToken, fresh, firstOutput = 4, 3, 701
	raw, err := json.Marshal([]any{request.SystemInstructions, request.Tools, request.Messages})
	if err != nil {
		t.Error(err)
	}
	prompt, shared := string(raw), 0
	for shared < min(len(prompt), len(m.before)) && prompt[shared] == m.before[shared] {
		shared++
	}
	m.before = prompt
	input, read := uint64(len(prompt)/bytesPerToken), uint64(shared/bytesPerToken)
	usage := models.Usage{InputTokens: input, OutputTokens: uint64(firstOutput + len(m.used)), CacheReadTokens: read, CacheWriteTokens: input - read - min(fresh, input-read)}
	m.used = append(m.used, usage)
	return usage
}

// forget has the provider lose its cache, so the next request reuses nothing.
func (m *cachedModel) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.before = ""
}

// noteReply reads the note when the person asks for it, writes a Recap when
// asked for one, and else answers with the number of messages it was sent.
func noteReply(t *testing.T, request models.ModelRequest) testkit.Script {
	last := request.Messages[len(request.Messages)-1]
	switch text := models.TextOf(last); {
	case strings.HasPrefix(text, recapAsk):
		return testkit.Text("## What happened\n- The note was read.\n\n## Key facts\n- The note says hello.\n")
	case last.Role == models.RoleUser && strings.Contains(text, "Read the note"):
		id := fmt.Sprintf("read-%d", len(request.Messages))
		return testkit.ToolCalls(toolCall(t, id, contract.ToolRead, contract.ReadArgs{Path: "notes.txt"}))
	}
	return testkit.Text(answerTo(request))
}

func answerTo(request models.ModelRequest) string {
	return fmt.Sprintf("Answer after %d messages.", len(request.Messages))
}

// turns are the requests of the Turns, without those that asked for a Recap,
// and what each used. A request that came in and has no usage yet is not one of
// them.
func (m *cachedModel) turns() (requests []models.ModelRequest, used []models.Usage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, request := range m.Requests()[:len(m.used)] {
		if !strings.HasPrefix(models.TextOf(request.Messages[len(request.Messages)-1]), recapAsk) {
			requests, used = append(requests, request), append(used, m.used[i])
		}
	}
	return requests, used
}

// total is what every request used together, those for a Recap included.
func (m *cachedModel) total() models.Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum models.Usage
	for _, u := range m.used {
		sum.InputTokens += u.InputTokens
		sum.OutputTokens += u.OutputTokens
		sum.CacheReadTokens += u.CacheReadTokens
		sum.CacheWriteTokens += u.CacheWriteTokens
	}
	return sum
}

// inspected is a conversation in the window, with the model and the Daemon
// that made it.
type inspected struct {
	*view
	c     *client.Client
	model *cachedModel
}

// ask sends a message and waits for the reply to the last request.
func (v *inspected) ask(text string) {
	v.t.Helper()
	before := v.model.Calls()
	v.tt.Type(text)
	v.tt.Key(0, ui.KeyEnter)
	v.wait(func() string {
		requests, _ := v.model.turns()
		if v.model.Calls() == before || len(requests) == 0 || !v.shows(answerTo(requests[len(requests)-1])) {
			return "answered " + text
		}
		return ""
	})
	atRest(v.t, v.c)
	v.untilGone("Working")
}

// events are the stored Events of the conversation, as the Daemon gives them.
func (v *inspected) events() []core.Event {
	v.t.Helper()
	sessions, err := v.c.Sessions(v.t.Context())
	if err != nil || len(sessions) != 1 {
		v.t.Fatalf("the Daemon lists %+v (%v)", sessions, err)
	}
	stream, err := v.c.Stream(v.t.Context(), sessions[0].ID, client.Position{})
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	var events []core.Event
	for number := uint64(0); number < stream.Head(); {
		e, err := stream.Next(v.t.Context())
		if err != nil {
			v.t.Fatal(err)
		}
		events, number = append(events, e), max(number, e.Head().Number)
	}
	return events
}

// lastOf is the last Event of a type.
func lastOf[E core.Event](t *testing.T, events []core.Event) E {
	t.Helper()
	var last E
	found := false
	for _, e := range events {
		if e, ok := e.(E); ok {
			last, found = e, true
		}
	}
	if !found {
		t.Fatalf("no %T among %d Events", last, len(events))
	}
	return last
}

// report is what Copy report as JSON of the Context view holds.
type report struct {
	Context     timeline.Context     `json:"context"`
	Turns       []timeline.TurnUsage `json:"turns"`
	Totals      models.Usage         `json:"totals"`
	Compactions []core.Compaction    `json:"compactions"`
}

// checkContext compares the open Context view with the Events and the
// requests behind it: the size of each part with the last request's
// context_built, that Event with the request the model got, each Turn's row
// with what the model said it used, and the totals with all of them.
func (v *inspected) checkContext(stage string) {
	v.t.Helper()
	requests, used := v.model.turns()
	request := requests[len(requests)-1]
	built := lastOf[core.ContextBuilt](v.t, v.events())
	if built.Messages != len(request.Messages) || built.Tools != len(request.Tools) || built.SystemBytes != len(request.SystemInstructions) {
		v.t.Errorf("%s: the Event says %d messages, %d tools and %d bytes of instructions, the model got %d, %d and %d", stage,
			built.Messages, built.Tools, built.SystemBytes, len(request.Messages), len(request.Tools), len(request.SystemInstructions))
	}
	v.checkParts(stage, built)

	got := v.copied()
	if len(got.Turns) != len(used) {
		v.t.Fatalf("%s: the window has %d Turns, the model answered %d", stage, len(got.Turns), len(used))
	}
	for i, turn := range got.Turns {
		if turn.Usage != used[i] {
			v.t.Errorf("%s: request %d shows %+v, the model used %+v", stage, i+1, turn.Usage, used[i])
		}
	}
	if total := v.model.total(); got.Totals != total {
		v.t.Errorf("%s: the totals are %+v, the requests add up to %+v", stage, got.Totals, total)
	}
}

// partNames name the part of the Context view that holds each kind.
var partNames = map[core.ContextPartKind]string{
	core.ContextPartKindInstruction: "Instructions", core.ContextPartKindTools: "Tool definitions", core.ContextPartKindSegment: "Segments",
	core.ContextPartKindUser: "Conversation", core.ContextPartKindReply: "Conversation", core.ContextPartKindReasoning: "Conversation", core.ContextPartKindToolCall: "Conversation",
	core.ContextPartKindToolResult: "Tool results", core.ContextPartKindNotice: "Notices",
}

// checkParts compares the parts of the bar, which name their exact size, with
// those the Event gives.
func (v *inspected) checkParts(stage string, built core.ContextBuilt) {
	v.t.Helper()
	sizes := map[string]int{}
	for _, part := range built.Parts {
		sizes[partNames[part.Kind]] += part.Tokens
	}
	// The part of the notices has a tooltip and no name of its own.
	delete(sizes, "Notices")
	for name, tokens := range sizes {
		if want := fmt.Sprintf("%s · %d tokens", name, tokens); tokens > 0 {
			if _, ok := v.tt.AccessNamed(want); !ok {
				v.t.Errorf("%s: no part %q in the Context view: %q", stage, want, v.tt.Texts())
			}
		}
	}
}

// preview opens the preview of the next request and returns what each row
// copies, by the name of the row.
func (v *inspected) preview() (names, bodies []string) {
	v.t.Helper()
	v.click("Preview")
	v.until("instructions", "#1")
	for _, node := range v.tt.AccessAll() {
		if name, ok := strings.CutPrefix(node.Name, "Copy "); ok && (strings.Contains(name, "#") || strings.HasPrefix(name, "System ") || strings.HasPrefix(name, "Tools ")) {
			names = append(names, name)
		}
	}
	for _, name := range names {
		v.click("Copy " + name)
		bodies = append(bodies, v.tt.Clipboard())
	}
	return names, bodies
}

// checkPreview compares a preview with the request that followed it, which
// begins with every message the preview shows.
func (v *inspected) checkPreview(stage string, names, bodies []string, request models.ModelRequest) {
	v.t.Helper()
	const heads = 2
	if len(bodies) < heads+1 || len(bodies)-heads >= len(request.Messages) {
		v.t.Fatalf("%s: the preview shows %q, the next request has %d messages", stage, names, len(request.Messages))
	}
	if bodies[0] != request.SystemInstructions {
		v.t.Errorf("%s: the instructions shown are not those sent", stage)
	}
	for _, tool := range request.Tools {
		if !strings.Contains(bodies[1], tool.ID+"\n"+tool.Description) {
			v.t.Errorf("%s: the preview has no tool %s", stage, tool.ID)
		}
	}
	for i, body := range bodies[heads:] {
		if want := sentText(request.Messages[i]); body != want {
			v.t.Errorf("%s: %s shows\n%s\nthe model got\n%s", stage, names[heads+i], body, want)
		}
	}
}

// sentText is what a message sent to the model says, its calls included.
func sentText(m models.Message) string {
	var lines []string
	parts := m.Parts
	if r := m.ToolResult; r != nil {
		lines = append(lines, fmt.Sprintf("Result %s · %s", r.CallID, r.Status))
		if len(parts) == 0 {
			parts = r.Content
		}
	}
	for _, part := range parts {
		lines = append(lines, part.Text)
	}
	for _, call := range m.ToolCalls {
		lines = append(lines, fmt.Sprintf("Call %s(%s)", call.ToolID, call.Arguments))
	}
	return strings.Join(lines, "\n")
}

// checkLedger opens the usage of the conversation from a reply. Its rows
// name every request, the newest first, with the output tokens the model said,
// and a line says that the last one reused nothing.
func (v *inspected) checkLedger(reply string) {
	v.t.Helper()
	if err := v.tt.RightClick(reply); err != nil {
		v.t.Fatal(err)
	}
	v.tt.Frame()
	v.click("Open usage")
	v.until("The last request could not reuse the cache", "Compaction · Segment #1")
	var outputs []string
	for _, text := range v.tt.Texts() {
		for _, u := range v.model.used {
			if text == fmt.Sprint(u.OutputTokens) {
				outputs = append(outputs, text)
			}
		}
	}
	var want []string
	for _, u := range slices.Backward(v.model.used) {
		want = append(want, fmt.Sprint(u.OutputTokens))
	}
	if !slices.Equal(outputs, want) {
		v.t.Errorf("the ledger shows the outputs %q, the model used %q", outputs, want)
	}
}

// openContext opens the Context view, and closeContext goes back to the
// conversation.
func (v *inspected) openContext() {
	v.t.Helper()
	v.app.ToggleContext()
	v.until("Breakdown")
}

func (v *inspected) closeContext() {
	v.t.Helper()
	v.app.ToggleContext()
	v.untilGone("Breakdown")
}

// copied is the report the open Context view copies.
func (v *inspected) copied() report {
	v.t.Helper()
	v.click("Copy report as JSON")
	var got report
	if err := json.Unmarshal([]byte(v.tt.Clipboard()), &got); err != nil {
		v.t.Fatal(err)
	}
	return got
}

// compact compacts the conversation from the open Context view, and compares
// what the view then says of it with the Event.
func (v *inspected) compact() {
	v.t.Helper()
	v.press("Compact now")
	v.until("1 event")
	atRest(v.t, v.c)
	got, ended := v.copied(), *lastOf[core.CompactionEnded](v.t, v.events()).Compaction
	if ended.RecapError != "" {
		v.t.Fatalf("the Recap failed: %+v", ended)
	}
	if len(got.Compactions) != 1 || !reflect.DeepEqual(got.Compactions[0], ended) {
		v.t.Errorf("the window shows the compactions %+v, the Event says %+v", got.Compactions, ended)
	}
	if total := v.model.total(); got.Totals != total {
		v.t.Errorf("the totals after a compaction are %+v, the requests add up to %+v", got.Totals, total)
	}
}

// The Context view of a conversation on a real Daemon says what the model got
// and what it used, before and after a compaction, and for a request that
// could not reuse its prefix. What the preview shows is what the next request
// begins with.
func TestInspectionShowsWhatTheModelGot(t *testing.T) {
	d, model := newDesk(t), newCachedModel(t)
	c, stop := serveDaemon(t, d, local.Config{
		DataDir: d.data, GlobalDir: configure(t, d, "ANTHROPIC_API_KEY=test-key\n"), Version: "test",
		NewModel: func(string, string) (models.Model, error) { return model, nil },
	})
	defer stop()
	v := &inspected{view: openWindow(t, c, d), c: c, model: model}
	defer v.app.Close()
	v.tt.Resize(e2eWidth, inspectHeight)
	v.until("Haiku 5.5")

	v.ask("Read the note, please")
	v.ask("What does it say?")
	v.openContext()
	v.checkContext("before the compaction")
	names, bodies := v.preview()
	v.closeContext()
	v.ask("Read the note once more")
	requests, _ := model.turns()
	v.checkPreview("before the compaction", names, bodies, requests[len(requests)-2])

	v.openContext()
	v.compact()
	names, bodies = v.preview()
	v.closeContext()
	v.ask("What did it say?")
	requests, _ = model.turns()
	v.checkPreview("after the compaction", names, bodies, requests[len(requests)-1])
	v.openContext()
	v.checkContext("after the compaction")
	v.checkBudget()
	v.closeContext()

	model.forget()
	v.ask("And now?")
	requests, used := model.turns()
	if last := used[len(used)-1]; last.CacheReadTokens != 0 || last.CacheWriteTokens == 0 {
		t.Fatalf("the last request used %+v, want one that reused nothing", last)
	}
	v.openContext()
	v.checkContext("after the cache was lost")
	v.closeContext()
	// The sidebar shows the last reply too, and its row has a menu of its own.
	v.click("Toggle sidebar")
	v.untilGone("New conversation")
	v.checkLedger(answerTo(requests[len(requests)-1]))
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("Compaction · Segment #1")
	v.checkSpeed(used)
	v.app.ToggleOverview()
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("Output speed")
	v.checkCache()
	v.app.ToggleOverview()
	v.tt.Key(0, ui.KeyEscape)
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("Hit rate")
	v.checkCost()
	v.app.ToggleOverview()
	v.tt.Key(0, ui.KeyEscape)
	v.untilGone("By pricing")
	v.checkFiles()
}

// checkBudget compares the budget of the segments in the open Context view with
// the Daemon's, and what they hold with the Event.
func (v *inspected) checkBudget() {
	v.t.Helper()
	sessions, err := v.c.Sessions(v.t.Context())
	if err != nil {
		v.t.Fatal(err)
	}
	report, err := v.c.Context(v.t.Context(), sessions[0].ID)
	if err != nil || report.SegmentBudgetTokens == 0 {
		v.t.Fatalf("the Daemon gives the budget %d (%v)", report.SegmentBudgetTokens, err)
	}
	held := 0
	for _, part := range lastOf[core.ContextBuilt](v.t, v.events()).Parts {
		if part.Kind == core.ContextPartKindSegment {
			held += part.Tokens
		}
	}
	short := func(n int) string {
		if n < 1000 {
			return fmt.Sprint(n)
		}
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1000), ".0") + "k"
	}
	v.until("Segment budget " + short(held) + " / " + short(report.SegmentBudgetTokens))
}

// checkFiles opens the Files view from its card. The one file the Agent read,
// twice, stands in it once.
func (v *inspected) checkFiles() {
	v.t.Helper()
	v.app.ToggleOverview()
	v.tt.Frame()
	v.openCardOf("Files card")
	v.until("1 file", "Read", "notes.txt")
	rows := 0
	for _, text := range v.tt.Texts() {
		if text == "notes.txt" {
			rows++
		}
	}
	if rows != 1 {
		v.t.Errorf("a file read twice stands in %d rows: %q", rows, v.tt.Texts())
	}
}

// rates are the prices of the model, as the Daemon gives them.
func (v *inspected) rates() contract.Rates {
	v.t.Helper()
	provider, err := v.c.Provider(v.t.Context(), "anthropic")
	if err != nil {
		v.t.Fatal(err)
	}
	for _, m := range provider.Models {
		if strings.HasSuffix(m.ID, pricedModel) && m.Rates != nil {
			return *m.Rates
		}
	}
	v.t.Fatalf("the Daemon has no rates for %s", pricedModel)
	return contract.Rates{}
}

// checkCost opens the Cost view from its card. It counts the tokens and the
// price of every request, the ones for a Recap included, names each request by
// what triggered it, and has the person's messages apart from the history.
func (v *inspected) checkCost() {
	v.t.Helper()
	v.app.ToggleOverview()
	v.press("Cost")
	v.until("By pricing", "Per request")
	total, rates := v.model.total(), v.rates()
	fresh := total.InputTokens - total.CacheReadTokens - total.CacheWriteTokens
	const perMillion = 1e6
	whole := 0.0
	texts := strings.Join(v.tt.Texts(), "\n")
	for _, kind := range []struct {
		name   string
		tokens uint64
		rate   float64
	}{{"Cache hit", total.CacheReadTokens, rates.CacheRead}, {"Not cached", fresh, rates.Input}, {"Cache write", total.CacheWriteTokens, rates.CacheWrite}, {"Output", total.OutputTokens, rates.Output}} {
		cost := float64(kind.tokens) * kind.rate / perMillion
		whole += cost
		if want := kind.name + "\n" + withCommas(kind.tokens) + " tokens\n"; !strings.Contains(texts, want) {
			v.t.Errorf("the Cost view does not say %q: %q", want, v.tt.Texts())
		}
	}
	for _, want := range []string{fmt.Sprintf("$%.3f\nTotal cost\n", whole), fmt.Sprintf("Requests\n%d\n", v.model.Calls()), "And now?", "Read · ", "Compaction · Segment #1", "User input", "History"} {
		if !strings.Contains(texts, want) {
			v.t.Errorf("the Cost view does not say %q: %q", want, v.tt.Texts())
		}
	}
}

// checkCache opens the Cache view from its card. Its totals are those of every
// request, the ones for a Recap included, and it lists the miss of the request
// that reused nothing.
func (v *inspected) checkCache() {
	v.t.Helper()
	v.app.ToggleOverview()
	v.press("Cache")
	v.until("Hit rate", "Total input")
	total := v.model.total()
	fresh := total.InputTokens - total.CacheReadTokens - total.CacheWriteTokens
	texts := strings.Join(v.tt.Texts(), "\n")
	for name, tokens := range map[string]uint64{"Total input": total.InputTokens, "Cache hit": total.CacheReadTokens, "Cache write": total.CacheWriteTokens, "Not cached": fresh} {
		if want := name + "\n" + withCommas(tokens) + "\n"; !strings.Contains(texts, want) {
			v.t.Errorf("the Cache view does not say %q: %q", want, v.tt.Texts())
		}
	}
	v.press("Cache misses")
	v.until("Cause unknown", "0.0%")
}

// withCommas writes a count as the window does: 52,927.
func withCommas(n uint64) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// checkSpeed opens the Speed view from its card. It counts each reply once and
// no compaction, adds up what the replies wrote, and has a gap where the
// compaction took place.
func (v *inspected) checkSpeed(used []models.Usage) {
	v.t.Helper()
	v.app.ToggleOverview()
	v.press("Speed")
	v.until("Output speed", "Total output")
	var output uint64
	for _, u := range used {
		output += u.OutputTokens
	}
	texts := strings.Join(v.tt.Texts(), "\n")
	for _, want := range []string{fmt.Sprintf("Replies\n%d\n", len(used)), "Total output\n" + withCommas(output) + "\n", "Compaction gaps\n1\n"} {
		if !strings.Contains(texts, want) {
			v.t.Errorf("the Speed view does not say %q: %q", want, v.tt.Texts())
		}
	}
}
