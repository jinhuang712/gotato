package window

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// costStep is one request of a conversation made for the Cost view: what
// triggered it, a tool with its arguments or, without a tool, a message, and
// the tokens it read from the cache, sent fresh, wrote to the cache and got as
// output. compacts and fails say that a compaction ended or failed before it.
type costStep struct {
	tool, says             string
	hit, fresh, write, out uint64
	compacts, fails        bool
}

// costStart is when the first request of the record started.
var costStart = time.Date(2026, 12, 14, 9, 12, 0, 0, time.UTC)

const (
	draftPrompt = "Keep the draft when switching conversations"
	raceCommand = "go test -race ./window"
)

// costRecord is the conversation the prototype of the view was approved with: 24
// requests, a minute apart.
var costRecord = []costStep{
	{says: draftPrompt, fresh: 1200, write: 9800, out: 514},
	{tool: contract.ToolRead, says: "/dev/gotato/window/draft.go", hit: 9800, fresh: 1530, write: 320, out: 254},
	{tool: contract.ToolRead, says: "/dev/gotato/window/conversation.go", hit: 10120, fresh: 3620, write: 1820, out: 622},
	{tool: contract.ToolRead, says: "/dev/gotato/window/composer.go", hit: 11940, fresh: 5700, write: 3810, out: 1080},
	{tool: contract.ToolBash, says: `rg -n "restoreDraft" apps/desktop`, hit: 15750, fresh: 1590, write: 260, out: 450},
	{tool: contract.ToolEdit, says: "/dev/gotato/window/draft.go", hit: 16010, fresh: 1870, write: 1310, out: 1842},
	{tool: contract.ToolBash, says: "go test ./window -run TestDraft", hit: 17320, fresh: 900, write: 1480, out: 300},
	{tool: contract.ToolRead, says: "/dev/gotato/window/standing_test.go", hit: 18800, fresh: 1730, write: 2660, out: 932},
	{tool: contract.ToolEdit, says: "/dev/gotato/window/draft_test.go", hit: 21460, fresh: 820, write: 510, out: 1218},
	{tool: contract.ToolBash, says: raceCommand, hit: 21970, fresh: 25040, write: 4700, out: 2630},
	{tool: contract.ToolRead, says: "/dev/gotato/window/session.go", hit: 32290, fresh: 1330, write: 1210, out: 454},
	{tool: contract.ToolEdit, says: "/dev/gotato/window/conversation.go", hit: 33500, fresh: 2640, write: 1530, out: 1412},
	{tool: contract.ToolBash, says: "go test -run TestDraftKeepsAttachment", hit: 35030, fresh: 560, write: 380, out: 315},
	{says: "Restore attachments together with the text", hit: 35410, fresh: 1850, write: 1610, out: 1137},
	{tool: "github.review_issue", says: "Review the draft persistence issue", hit: 37020, fresh: 2850, write: 3150, out: 952},
	{tool: contract.ToolWebSearch, says: "macOS text input restoration", hit: 40170, fresh: 6310, write: 2830, out: 786},
	{tool: contract.ToolRead, says: "/dev/gotato/window/attached.go", hit: 43000, fresh: 2460, write: 3170, out: 490},
	{tool: contract.ToolEdit, says: "/dev/gotato/window/attached.go", hit: 46170, fresh: 910, write: 480, out: 1230},
	{tool: contract.ToolBash, says: "go test ./window -run TestAttachments", hit: 46650, fresh: 1260, write: 2240, out: 585},
	{tool: contract.ToolBash, says: "Run all desktop checks", hit: 48890, fresh: 15890, write: 3480, out: 1840},
	{tool: contract.ToolRead, says: "/dev/gotato/window/composer_test.go", hit: 56240, fresh: 1720, write: 690, out: 332},
	{tool: contract.ToolEdit, says: "/dev/gotato/window/composer_test.go", hit: 56930, fresh: 1240, write: 2350, out: 1380},
	{tool: contract.ToolBash, says: "go test ./window -run TestRestoreDraft", hit: 59280, fresh: 840, write: 270, out: 458},
	{says: "Check that Escape keeps my draft", hit: 59550, fresh: 310, write: 170, out: 906},
}

// compactedRecord is costRecord with a compaction before its 11th request and
// one that failed before its 18th.
func compactedRecord() []costStep {
	out := append([]costStep{}, costRecord...)
	out[10].compacts, out[17].fails = true, true
	return out
}

// manyCosts is a conversation of n requests, with a high one now and then.
func manyCosts(n int) []costStep {
	out := make([]costStep, n)
	for i := range out {
		step := costRecord[i%len(costRecord)]
		step.fresh += uint64(i%37) * 90
		step.compacts = i > 0 && i%200 == 0
		out[i] = step
	}
	out[n/3].fresh = 90_000
	return out
}

// costCall is the call of the tool that triggers a step. A tool of an MCP server
// and the checks name their purpose and no target.
func costCall(step costStep, i int) models.ToolCall {
	args := map[string]any{"path": step.says, "command": step.says, "query": step.says}
	if step.tool == "github.review_issue" || step.says == "Run all desktop checks" {
		args = map[string]any{"tool_call_recap": step.says}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	return models.ToolCall{ID: models.ToolCallID(fmt.Sprint("call-", i)), ToolID: step.tool, Arguments: raw}
}

// costEvents are the Events of a conversation of the given steps in one Run.
func costEvents(steps []costStep) []core.Event {
	w := &costWriter{}
	w.put(core.RunStarted{Header: w.head(0, costStart)})
	for i, step := range steps {
		w.step(steps, i, step)
	}
	return w.events
}

type costWriter struct{ events []core.Event }

func (w *costWriter) put(e core.Event) { w.events = append(w.events, e) }

func (w *costWriter) head(turn int, at time.Time) core.Header {
	return core.Header{SessionID: "s1", RunID: "run-1", Turn: models.TurnNumber(turn), Number: uint64(len(w.events) + 1), Time: at}
}

func (w *costWriter) step(steps []costStep, i int, step costStep) {
	turn, at := i+1, costStart.Add(time.Duration(i)*time.Minute)
	if step.tool == "" {
		message := models.UserMessage(step.says)
		message.ID = models.MessageID(fmt.Sprint("ask-", i))
		w.put(core.MessageCommitted{Header: w.head(i, at), Message: message, Source: core.MessageSourcePrompt})
	}
	w.compaction(step, i, at.Add(-20*time.Second))
	w.put(core.TurnStarted{Header: w.head(turn, at)})
	w.put(core.ContextBuilt{Header: w.head(turn, at), Parts: costSizes(steps[:i+1])})
	id := models.MessageID(fmt.Sprint("reply-", i))
	w.put(core.ReplyStarted{Header: w.head(turn, at), MessageID: id})
	message := models.AssistantMessage("Done.")
	message.ID = id
	if i+1 < len(steps) && steps[i+1].tool != "" {
		message.ToolCalls = []models.ToolCall{costCall(steps[i+1], i+1)}
	}
	at = at.Add(8 * time.Second)
	w.put(core.ReplyEnded{Header: w.head(turn, at), Message: message, Model: pricedModel})
	for _, call := range message.ToolCalls {
		w.put(core.ToolResultCommitted{Header: w.head(turn, at.Add(4*time.Second)), CallID: call.ID, Status: models.ToolResultStatusOK})
	}
	w.put(core.TurnEnded{Header: w.head(turn, at.Add(5*time.Second)), Usage: step.usage()})
}

func (w *costWriter) compaction(step costStep, i int, at time.Time) {
	used := &models.Usage{InputTokens: 21_000, CacheReadTokens: 14_000, OutputTokens: 1100}
	if step.compacts {
		w.put(core.CompactionEnded{Header: w.head(i, at), Why: core.CompactionWhyPastCeiling, Compaction: &core.Compaction{At: at, Segment: i/200 + 1, RecapUsage: used}})
	}
	if step.fails {
		w.put(core.CompactionFailed{Header: w.head(i, at), Why: core.CompactionWhyPastCeiling, Cause: models.CodeModelFailure, RecapUsage: used})
	}
}

func (step costStep) usage() models.Usage {
	return models.Usage{InputTokens: step.hit + step.fresh + step.write, CacheReadTokens: step.hit, CacheWriteTokens: step.write, OutputTokens: step.out}
}

// costSaid is the size of a message of the person.
const costSaid = 600

// costSizes are the parts of the last request of steps: a setup, a result of
// each tool called so far, the messages and a history that grows.
func costSizes(steps []costStep) []core.ContextPart {
	parts := []core.ContextPart{{Kind: core.ContextPartKindInstruction, Tokens: 2200}, {Kind: core.ContextPartKindTools, Tokens: 2000}}
	for i, step := range steps[max(len(steps)-30, 0):] {
		if step.tool != "" {
			parts = append(parts, core.ContextPart{Kind: core.ContextPartKindToolResult, Name: step.tool, Tokens: 1100 + 150*i})
		}
		said := 0
		if step.tool == "" {
			said = costSaid
		}
		parts = append(parts, core.ContextPart{Kind: core.ContextPartKindUser, Tokens: said}, core.ContextPart{Kind: core.ContextPartKindReply, Tokens: 800 - said})
	}
	return parts
}

// costViewApp is an App whose open conversation has the given steps, a minute
// after its last request.
func costViewApp(t *testing.T, steps []costStep) (*App, *conversation) {
	t.Helper()
	a, cv := usageAppWith(t, costEvents(steps))
	now := costStart.Add(time.Duration(len(steps)) * time.Minute)
	a.cfg.Now = func() time.Time { return now }
	return a, cv
}

// costRig is a conversation of the given steps with the Cost view open.
func costRig(t *testing.T, steps []costStep, width, height float32) *cardRig {
	t.Helper()
	a, _ := costViewApp(t, steps)
	return costRigOf(t, a, width, height)
}

func costRigOf(t *testing.T, a *App, width, height float32) *cardRig {
	t.Helper()
	r := &cardRig{t, a, ui.NewTester(a.View, width, height)}
	a.panes.openInspection(inspectionTarget{card: cardCost})
	settle(r.tt)
	return r
}

// costPoint is the middle of request i of n on a chart of the Cost view, from 1.
func (r *cardRig) costPoint(name string, i, n int) ui.Point {
	r.t.Helper()
	foot := float32(trendFoot)
	if name == "Per request chart" {
		foot = trendAxisFoot
	}
	area := trendRoom{costGutter, costGutter, foot}.area(r.mustFind(name))
	return ui.Point{X: area.X + area.W*(float32(i)-0.5)/float32(n), Y: area.Y + area.H/2}
}

// noRates takes the rates off every model.
func noRates(a *App) {
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].Rates = nil
		}
		return models
	})
}
