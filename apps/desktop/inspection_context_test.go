package desktop_test

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// contextChecks compare the Context view of an inspected conversation with the
// Events and the requests behind it.
type contextChecks struct{ *inspected }

// check compares the open Context view with the Events and the requests behind
// it: the size of each part with the last request's context_built and the
// model's count of that request, the size of all with that count, the Event
// with the request the model got, each Turn's row with what the model said it
// used, and the totals with all of them.
func (v contextChecks) check(stage string) {
	v.t.Helper()
	requests, used := v.model.turns()
	request := requests[len(requests)-1]
	built := lastOf[core.ContextBuilt](v.t, v.events())
	if built.Messages != len(request.Messages) || built.Tools != len(request.Tools) || built.SystemBytes != len(request.SystemInstructions) {
		v.t.Errorf("%s: the Event says %d messages, %d tools and %d bytes of instructions, the model got %d, %d and %d", stage,
			built.Messages, built.Tools, built.SystemBytes, len(request.Messages), len(request.Tools), len(request.SystemInstructions))
	}
	counted := used[len(used)-1].InputTokens
	v.checkParts(stage, built, counted)

	got := v.copied()
	if got.Context.TotalTokens != int(counted) {
		v.t.Errorf("%s: the Context holds %d tokens, the model counted %d", stage, got.Context.TotalTokens, counted)
	}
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
	core.ContextPartKindInstruction: "Instructions", core.ContextPartKindTools: "Tools", core.ContextPartKindSegment: "Segments",
	core.ContextPartKindUser: "Conversation", core.ContextPartKindReply: "Conversation", core.ContextPartKindReasoning: "Conversation", core.ContextPartKindToolCall: "Conversation",
	core.ContextPartKindToolResult: "Tool results", core.ContextPartKindNotice: "Notices",
}

// grouped writes a count under a million as the window does, with a comma after
// its thousands.
func grouped(n int) string {
	const thousand = 1000
	if n < thousand {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%d,%03d", n/thousand, n%thousand)
}

// inCounted gives tokens of the request that built estimates in the tokens the
// model counted it in.
func inCounted(built core.ContextBuilt, counted uint64, tokens int) int {
	total := 0
	for _, part := range built.Parts {
		total += part.Tokens
	}
	return int(math.Round(float64(tokens) * float64(counted) / float64(total)))
}

// checkParts compares the parts of the bar, which name their exact size, with
// those the Event gives, in the tokens the model counted.
func (v contextChecks) checkParts(stage string, built core.ContextBuilt, counted uint64) {
	v.t.Helper()
	sizes := map[string]int{}
	for _, part := range built.Parts {
		sizes[partNames[part.Kind]] += part.Tokens
	}
	// The part of the notices has a tooltip and no name of its own.
	delete(sizes, "Notices")
	for name, tokens := range sizes {
		if want := fmt.Sprintf("%s · %s tokens", name, grouped(inCounted(built, counted, tokens))); tokens > 0 {
			if _, ok := v.tt.AccessNamed(want); !ok {
				v.t.Errorf("%s: no part %q in the Context view: %q", stage, want, v.tt.Texts())
			}
		}
	}
}

// preview opens the preview of the next request and returns what each row
// copies, by the name of the row.
func (v contextChecks) preview() (names, bodies []string) {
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
func (v contextChecks) checkPreview(stage string, names, bodies []string, request models.ModelRequest) {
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

// compact compacts the conversation from the open Context view, and compares
// what the view then says of it with the Event.
func (v contextChecks) compact() {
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

// checkBudget compares the budget of the segments in the open Context view with
// the Daemon's, and what they hold with the Event, both in the tokens the model
// counted the last request in.
func (v contextChecks) checkBudget() {
	v.t.Helper()
	sessions, err := v.c.Sessions(v.t.Context())
	if err != nil {
		v.t.Fatal(err)
	}
	report, err := v.c.Context(v.t.Context(), sessions[0].ID)
	if err != nil || report.SegmentBudgetTokens == 0 {
		v.t.Fatalf("the Daemon gives the budget %d (%v)", report.SegmentBudgetTokens, err)
	}
	held, built := 0, lastOf[core.ContextBuilt](v.t, v.events())
	for _, part := range built.Parts {
		if part.Kind == core.ContextPartKindSegment {
			held += part.Tokens
		}
	}
	_, used := v.model.turns()
	counted := used[len(used)-1].InputTokens
	short := func(n int) string {
		n = inCounted(built, counted, n)
		if n < 1000 {
			return strconv.Itoa(n)
		}
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1000), ".0") + "k"
	}
	v.until("Segment budget " + short(held) + " / " + short(report.SegmentBudgetTokens))
}
