package window

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// usageReads are the files the usage conversation reads: six that no kind
// names, three documents, two sheets and two files of code, so that each kind
// of file has a count of its own. usageViews are the images it looks at.
var (
	usageReads = []string{
		"/Users/sam/dev/gotato/data/archive.zip", "/Users/sam/dev/gotato/data/a.bin", "/Users/sam/dev/gotato/data/b.bin",
		"/Users/sam/dev/gotato/data/c.bin", "/Users/sam/dev/gotato/data/d.bin", "/Users/sam/dev/gotato/data/e.bin",
		"/Users/sam/dev/gotato/docs/report.pdf", "/Users/sam/dev/gotato/data/budget.xlsx", "/Users/sam/dev/gotato/cmd/main.go",
		"/Users/sam/notes/ideas.md", "/Users/sam/dev/gotato/docs/notes/plan.txt", "/Users/sam/dev/gotato/data/costs.csv",
		"/Users/sam/dev/gotato/apps/desktop/window/cards.go",
	}
	usageViews = []string{"/Users/sam/dev/gotato/docs/shot.png"}
)

// usageSkills are the skills it loads, and usageSearches the searches it makes,
// each with a count of its own.
var (
	usageSkills   = []string{"spreadsheet", "invoice-check", "docs", "notes"}
	usageSearches = []string{"invoice header rules", "e-invoice numbering", "vat rates", "invoice archive", "tax codes"}
)

// usagePages are the pages it fetches, with the titles they state.
var usagePages = [][2]string{{"https://tax.example.com/invoice-rules", "Invoice rules"}, {"https://help.example.com/faq", ""}, {"ftp://files.example.com/old", "Old files"}}

// usageTurn is what one request of the usage conversation used of the cache.
// switched says a dated version of the model answered it, which misses the
// cache for a reason the card can name.
type usageTurn struct {
	read, write, fresh uint64
	switched           bool
}

// usageTurns are the requests of the usage conversation: the cache fills, one
// request misses it, and it fills again.
var usageTurns = []usageTurn{
	{0, 9000, 300, false}, {9000, 3000, 200, false}, {12000, 3000, 250, false}, {15000, 400, 300, false}, {800, 15000, 350, true},
	{15800, 1100, 200, false}, {16900, 1400, 400, false}, {18300, 900, 300, false},
}

// usageTool is a tool whose result carries the facts that meta reads from the
// arguments of the call.
func usageTool(id string, meta func(args map[string]any) map[string]string) models.Tool {
	tool := testkit.NewFakeTool(id, "ok")
	tool.Handler = func(_ context.Context, use models.ToolUse) (models.ToolResult, error) {
		var args map[string]any
		_ = json.Unmarshal(use.Arguments, &args)
		result := tool.Result.Clone()
		result.Metadata = meta(args)
		return result, nil
	}
	return tool
}

// usageTools are the tools the usage conversation calls.
func usageTools() []models.Tool {
	path := func(args map[string]any) map[string]string {
		p, _ := args["path"].(string)
		return map[string]string{contract.MetaPath: p}
	}
	tools := []models.Tool{
		testkit.NewFakeTool(contract.ToolUpdateSession, "Noted."),
		usageTool(contract.ToolEdit, func(args map[string]any) map[string]string {
			p, _ := args["path"].(string)
			return map[string]string{contract.MetaPath: p, contract.MetaAdded: "42", contract.MetaRemoved: "118"}
		}),
		usageTool(contract.ToolRead, path), usageTool(contract.ToolView, path),
		usageTool(contract.ToolWebFetch, func(args map[string]any) map[string]string {
			for _, page := range usagePages {
				if args["url"] == page[0] && page[1] != "" {
					return map[string]string{contract.MetaTitle: page[1]}
				}
			}
			return nil
		}),
		usageTool(contract.ToolWebSearch, func(map[string]any) map[string]string { return nil }),
	}
	for _, name := range usageSkills {
		tools = append(tools, usageTool(contract.SkillTool(name), func(map[string]any) map[string]string {
			return map[string]string{contract.MetaSkill: name}
		}))
	}
	return tools
}

// usageScripts are the model's requests: the first reads, views, loads and
// fetches everything, and each one after it uses the cache as turns say.
func usageScripts(t *testing.T, reads []string, turns []usageTurn) []testkit.Script {
	t.Helper()
	steps := contract.SessionUpdate{Title: "Check the invoices", Steps: []contract.Step{
		{Label: "Read the invoices", State: contract.StepDone}, {Label: "Check the rules", State: contract.StepInProgress}, {Label: "Write the report", State: contract.StepPending}}}
	calls := []models.ToolCall{
		call(t, "u1", contract.ToolUpdateSession, steps),
		call(t, "e1", contract.ToolEdit, contract.EditArgs{Path: "/Users/sam/dev/gotato/apps/desktop/window/chat.go"}),
	}
	for i, path := range reads {
		calls = append(calls, call(t, fmt.Sprint("r", i), contract.ToolRead, contract.ReadArgs{Path: path}))
	}
	for i, path := range usageViews {
		calls = append(calls, call(t, "v"+string(rune('a'+i)), contract.ToolView, contract.ViewArgs{Path: path}))
	}
	for i, name := range usageSkills {
		calls = append(calls, call(t, "s"+string(rune('a'+i)), contract.SkillTool(name), nil))
	}
	for i, words := range usageSearches {
		calls = append(calls, call(t, "q"+string(rune('a'+i)), contract.ToolWebSearch, contract.WebSearchArgs{Query: words}))
	}
	for i, page := range usagePages {
		calls = append(calls, call(t, "p"+string(rune('a'+i)), contract.ToolWebFetch, contract.WebFetchArgs{URL: page[0]}))
	}
	var scripts []testkit.Script
	for i, turn := range turns {
		script := testkit.Text("Done.")
		if i == 0 {
			script = testkit.ToolCalls(calls...)
		}
		model := pricedModel
		if turn.switched {
			model += "-20261101"
		}
		usage := models.ModelEvent{Kind: models.ModelEventKindUsage, Model: model, Usage: models.Usage{
			InputTokens: turn.read + turn.write + turn.fresh, CacheReadTokens: turn.read, CacheWriteTokens: turn.write, OutputTokens: 200}}
		last := len(script) - 1
		scripts = append(scripts, append(append(testkit.Script{}, script[:last]...), usage, script[last]))
	}
	return scripts
}

// The clock of the usage conversation: its last request starts usageAge before
// fixedNow, each request starts usageGap after the one before, the first piece
// of a reply comes usageFirstToken after the request, and the reply ends
// usageReply after it. The 200 tokens of a reply then come at 125 a second.
const (
	usageAge        = 18 * time.Minute
	usageGap        = 10 * time.Second
	usageFirstToken = 600 * time.Millisecond
	usageReply      = 2200 * time.Millisecond
)

// usageClocked sets the times of the Events that make the speed of a request
// to the clock above, so that every run of the fixture is the same: a fake
// model answers in microseconds, and a speed from those is absurd.
func usageClocked(events []core.Event) []core.Event {
	starts := 0
	for _, e := range events {
		if _, ok := e.(core.ReplyStarted); ok {
			starts++
		}
	}
	var start time.Time
	out := make([]core.Event, len(events))
	for i, e := range events {
		switch e := e.(type) {
		case core.ReplyStarted:
			starts--
			start = fixedNow.Add(-usageAge - time.Duration(starts)*usageGap)
			e.Time = start
			out[i] = e
		case core.TextDelta:
			e.Time = start.Add(usageFirstToken)
			out[i] = e
		case core.ReasoningDelta:
			e.Time = start.Add(usageFirstToken)
			out[i] = e
		case core.ReplyPartKept:
			e.Time = start.Add(usageFirstToken)
			out[i] = e
		case core.ReplyEnded:
			e.Time = start.Add(usageReply)
			out[i] = e
		case core.CompactionEnded:
			// The request that writes a Recap has no Events of its own: it
			// starts as what came before it ends, and takes as long as a reply.
			start = start.Add(usageReply)
			e.Time = start.Add(usageReply)
			if e.Compaction != nil {
				kept := *e.Compaction
				kept.ElapsedMS = float64(usageReply.Milliseconds())
				kept.RecapElapsedMS = kept.ElapsedMS
				e.Compaction = &kept
			}
			out[i] = e
		default:
			out[i] = e
		}
	}
	return out
}

// usageEvents runs the usage conversation on a real Session with a fake model:
// one request to each prompt but the first, which takes two. Its requests are
// timed by usageClocked.
func usageEvents(t *testing.T, reads []string, turns []usageTurn) []core.Event {
	t.Helper()
	ctx := context.Background()
	session, err := core.NewSession(ctx, core.WithModel(testkit.NewFakeModel(usageScripts(t, reads, turns)...)), core.WithTools(usageTools()...))
	if err != nil {
		t.Fatal(err)
	}
	recorder := testkit.RecordEvents(session)
	for range len(turns) - 1 {
		if _, err := session.Prompt(ctx, models.UserMessage("Go on.")); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return usageClocked(recorder.Events())
}

// usageApp is the sample App with the usage conversation open: its model has
// rates and keeps its cache an hour. The clock stands at fixedNow, usageAge
// after the last request, which leaves 42 minutes.
func usageApp(t *testing.T) (*App, *conversation) {
	t.Helper()
	return usageAppOf(t, usageReads, usageTurns)
}

// usageAppOf is usageApp where the conversation reads the given files and makes
// the given requests.
func usageAppOf(t *testing.T, reads []string, turns []usageTurn) (*App, *conversation) {
	t.Helper()
	return usageAppWith(t, usageEvents(t, reads, turns))
}

// usageAppWith is usageApp where the conversation holds the given Events.
func usageAppWith(t *testing.T, events []core.Event) (*App, *conversation) {
	t.Helper()
	a := sampleApp()
	setCatalogModels(a, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			if models[i].ID == "anthropic/"+pricedModel {
				models[i].Rates, models[i].WindowTokens, models[i].CacheMinutes = &sonnetRates, 200_000, 60
			}
		}
		return models
	})
	cv := newConversation("s1", func() {})
	state := cv.live.Peek()
	state.Apply(sampleCreated())
	for _, e := range events {
		state.Apply(e)
	}
	cv.live.Notify()
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	a.tasks.hear([]contract.TaskInfo{{ID: "t1", Session: "s1", Command: "npm run dev", Log: "/tmp/t1.log", Running: true, StartedAt: fixedNow.Add(-125 * time.Second)}})
	a.cfg.Now = func() time.Time { return fixedNow }
	return a, cv
}

// usageStaged is the usage conversation but for its last request, and the Events
// of that request, which the test applies when it likes.
func usageStaged(t *testing.T) (*App, *conversation, []core.Event) {
	t.Helper()
	events := usageEvents(t, usageReads, usageTurns)
	split := 0
	for i, e := range events {
		if _, ok := e.(core.RunStarted); ok {
			split = i
		}
	}
	a, cv := usageAppWith(t, events[:split])
	return a, cv, slices.Clone(events[split:])
}

// sampleCreated opens a Session whose profile names the priced model.
func sampleCreated() core.Event {
	return core.SessionCreated{Metadata: map[string]string{contract.SessionAgent: contract.ProfileName("anthropic/"+pricedModel, "high")}}
}

// priceSonnet gives the model of the sample its rates in a's catalog.
func priceSonnet(a *App) {
	setCatalogModels(a, func(list []contract.ModelInfo) []contract.ModelInfo {
		for i := range list {
			if list[i].ID == "anthropic/"+pricedModel {
				list[i].Rates = &sonnetRates
			}
		}
		return list
	})
}

// copied is the report that Copy report as JSON writes.
func copied(t *testing.T, a *App, cv *conversation) []byte {
	t.Helper()
	report, err := a.contextJSON(cv)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(report)
}
