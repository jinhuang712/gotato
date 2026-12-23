package window

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sample of compactions: what its model writes as a Recap and as the
// Recap of a merge, the ceiling the first file it reads passes, and the
// tokens of a file.
const (
	sampleRecap       = "## What happened\nThe window was split in two files, and its tests pass."
	sampleMergedRecap = "## What happened\nThe window was split, and the README was brought up to date."
	sampleCeiling     = 2500
	sampleFileTokens  = 1000
)

// The usage of each Turn of the sample of compactions, and of each Recap.
var (
	sampleTurnUsage  = models.Usage{InputTokens: 1200, CacheReadTokens: 400, OutputTokens: 60, TotalTokens: 1260}
	sampleRecapUsage = models.Usage{InputTokens: 9000, CacheReadTokens: 8000, OutputTokens: 700, TotalTokens: 9700}
)

// withUsage is script with the usage of its request before its end.
func withUsage(script testkit.Script, usage models.Usage) testkit.Script {
	return slices.Insert(slices.Clone(script), len(script)-1, models.ModelEvent{Kind: models.ModelEventKindUsage, Model: pricedModel, Usage: usage})
}

// compactedEvents plays two prompts on a Runner whose model writes the
// Recaps, and returns the Events a Client reads. Each prompt reads a file and
// then answers. The first file passes the ceiling, so its Run is compacted
// before its answer, and a compaction on demand follows, which closes a second
// Segment and merges the two.
func compactedEvents(t *testing.T) []core.Event {
	t.Helper()
	ctx := context.Background()
	calls := 0
	model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
		last := request.Messages[len(request.Messages)-1]
		script, usage := testkit.Text("Done."), sampleTurnUsage
		switch {
		case strings.Contains(models.TextOf(last), "## What happened") && len(request.Messages) == 1:
			script, usage = testkit.Text(sampleMergedRecap), sampleRecapUsage
		case strings.Contains(models.TextOf(last), "## What happened"):
			script, usage = testkit.Text(sampleRecap), sampleRecapUsage
		case last.ToolResult == nil:
			calls++
			script = testkit.ToolCalls(call(t, fmt.Sprintf("c%d", calls), contract.ToolRead, contract.ReadArgs{Path: "window/chat.go"}))
		}
		return withUsage(script, usage), nil
	})
	profiles := profile.NewRegistry(nil)
	name := contract.ProfileName("anthropic/"+pricedModel, "high")
	agent := profile.AgentProfile{Name: name, Model: model, Tools: []models.Tool{testkit.NewFakeTool(contract.ToolRead, strings.Repeat("a\nb ", sampleFileTokens))}}
	agent.Compact = compaction.Compactor{Recap: compaction.ModelRecap{}, Cut: compaction.TailBudget{KeepMessages: 1}}
	agent.Compact.CeilingTokens, agent.Compact.SegmentBudgetTokens = sampleCeiling, sampleCeiling/10
	if err := profiles.RegisterAgentProfileInline(agent); err != nil {
		t.Fatal(err)
	}
	memory := store.NewMemoryStore()
	runner, err := host.New(host.Config{Store: store.Store{Records: memory, Liveness: memory}, Profiles: profiles, DefaultAgent: name})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(ctx) })
	session, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: name})
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"Split the window in two files.", "Bring the README up to date."} {
		if _, err := runner.Run(ctx, host.RunRequest{SessionID: session.ID, Prompt: prompt}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runner.Compact(ctx, session.ID, compaction.CompactConfig{}); err != nil {
		t.Fatal(err)
	}
	events, err := runner.Events(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	return usageClocked(events)
}

// compactedApp is the sample App, whose model has rates, with the sample of
// compactions open.
func compactedApp(t *testing.T) (*App, *conversation) {
	t.Helper()
	a := sampleApp()
	setCatalogModels(a, func(list []contract.ModelInfo) []contract.ModelInfo {
		for i := range list {
			if list[i].ID == "anthropic/"+pricedModel {
				list[i].Rates, list[i].WindowTokens = &sonnetRates, 2*sampleCeiling
			}
		}
		return list
	})
	cv := newConversation("s1", func() {})
	for _, e := range compactedEvents(t) {
		cv.live.Peek().Apply(e)
	}
	a.convs.byID["s1"] = cv
	a.convs.selected.Set("s1")
	return a, cv
}

// The request that writes a compaction's Recap is paid for, so the usage
// table has a row for it in reverse request order, the totals and
// the money count it, and the Turns keep their numbers and their last one.
func TestUsageCountsTheRequestOfACompaction(t *testing.T) {
	a, cv := compactedApp(t)
	state := cv.live.Peek()
	rows := a.usageRows(state.Requests())
	var names []string
	for _, row := range rows {
		names = append(names, row.cells[0])
	}
	if got, want := strings.Join(names, ","), "Request,Compaction,Compaction,4,3,2,Compaction,1,Total"; got != want {
		t.Fatalf("rows = %s, want %s", got, want)
	}
	turns, recaps := uint64(4), uint64(3)
	if got, want := rows[len(rows)-1].cells[1], thousands(int(turns*(1200-400)+recaps*(9000-8000))); got != want {
		t.Errorf("the total of fresh input = %s, want %s", got, want)
	}
	want := float64(turns)*timeline.Cost(sampleTurnUsage, sonnetRates) + float64(recaps)*timeline.Cost(sampleRecapUsage, sonnetRates)
	if got, ok := a.usage.spent(state.Requests()); !ok || money(got) != money(want) {
		t.Errorf("spent = %s %v, want %s", money(got), ok, money(want))
	}
	if state.Context().Usage != sampleTurnUsage || len(state.Turns()) != int(turns) {
		t.Errorf("the last Turn used %+v of %d Turns", state.Context().Usage, len(state.Turns()))
	}
	var report contextReport
	if err := json.Unmarshal([]byte(a.contextJSON(cv)), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Turns) != int(turns) || report.Totals != timeline.Sum(state.Requests()) || report.CostUSD == nil || money(*report.CostUSD) != money(want) {
		t.Errorf("the copied report has %d turns, totals %+v and cost %v", len(report.Turns), report.Totals, report.CostUSD)
	}
}

// openCompacted opens the sample of compactions in the rig.
func (r *rig) openCompacted() *conversation {
	r.t.Helper()
	r.app.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	r.app.open("s1")
	events := compactedEvents(r.t)
	r.hand(events)
	cv := r.app.convs.byID["s1"]
	head := events[len(events)-1].Head().Number
	r.until("the compactions arrive", func() bool { return cv.live.Peek().Head() == head })
	return cv
}

// A click on a compaction's line unfolds the Recap the model wrote of what
// was closed, a second click folds it, and the line of a merge unfolds the
// Recap of the merge.
func TestACompactionUnfoldsWhatItKept(t *testing.T) {
	r := newRig(t)
	cv := r.openCompacted()
	var lines []*timeline.Item
	for _, it := range cv.live.Peek().Items() {
		if it.Kind == timeline.ItemCompaction {
			lines = append(lines, it)
		}
	}
	if len(lines) != 3 || len(lines[2].Compaction.Merged) != 2 {
		t.Fatalf("the sample has %d compactions, want 3 with a merge last", len(lines))
	}
	merge := compactionText(lines[2].Compaction)
	if r.shows("README was brought up to date") {
		t.Fatalf("the merged Segment shows before a click: %q", r.tt.Texts())
	}
	click := func() {
		t.Helper()
		if err := r.tt.Click(merge); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
	}
	click()
	if !r.shows("README was brought up to date") || r.shows("split in two files, and its tests pass") {
		t.Errorf("the merge unfolds %q", r.tt.Texts())
	}
	click()
	if r.shows("README was brought up to date") {
		t.Errorf("a second click leaves it open: %q", r.tt.Texts())
	}
	if text := lines[0].Text; text != sampleRecap {
		t.Errorf("the first compaction unfolds %q, want its Recap alone", text)
	}
}

func TestSnapshotCompactionUsage(t *testing.T) {
	a, _ := compactedApp(t)
	a.panes.openInspection(inspectionTarget{card: usageTarget})
	snap(t, "compaction-usage", snapWidth, snapHeight, a.View)
}

func TestSnapshotCompactionOpen(t *testing.T) {
	a, cv := compactedApp(t)
	for _, it := range cv.live.Peek().Items() {
		if it.Kind == timeline.ItemCompaction {
			cv.open.Add(it.ID)
		}
	}
	snap(t, "compaction-open", snapWidth, snapHeight+200, a.View)
}
