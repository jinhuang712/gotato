package workload_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// compactingTurns is how many Turns the compacting plays take: enough for dozens
// of compactions and several merges, under the race detector too.
const compactingTurns = 300

// windowedLogging gives the long_session Model its window, and keeps the JSON
// of every request it received, in order.
type windowedLogging struct {
	inner  models.Model
	window int
	log    *requestLog
}

func (m windowedLogging) Stream(ctx context.Context, request models.ModelRequest) (models.ModelStream, error) {
	b, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	m.log.add(b)
	return m.inner.Stream(ctx, request)
}

// Config states the window, so the Runner takes the default ceiling from it.
func (m windowedLogging) Config() models.ModelConfig {
	return models.ModelConfig{Facts: models.ModelFacts{Window: models.WindowTokens(m.window)}}
}

func longRunner(t *testing.T, st store.Store, task reftasks.Task, model models.Model, instance string) *host.Runner {
	t.Helper()
	agent := profile.AgentProfile{Name: task.Name, Model: model, Instruction: task.Instruction, Tools: task.Tools, ToolSets: task.ToolSets, Limits: task.Limits}
	if task.Recap {
		agent.Compact.Recap = compaction.ModelRecap{}
	}
	runner, err := host.New(workload.WithAgents(host.Config{Store: st, Instance: instance}, []profile.AgentProfile{agent}...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}

// playLongAcross plays a compacting task as Runs that move between instances
// and reloads (a, a after a reload, b, a after a reload, and so on), and hands
// each Run's end to check. It returns the Session's ID and the requests.
func playLongAcross(t *testing.T, st store.Store, task reftasks.Task, afterRun func(runner *host.Runner, id string)) (string, [][]byte) {
	t.Helper()
	ctx := context.Background()
	log := &requestLog{}
	model := windowedLogging{inner: task.Model, window: task.Window, log: log}
	stages := []string{"a", "a", "b", "a"}
	runner := longRunner(t, st, task, model, "a")
	s, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: task.Name})
	if err != nil {
		t.Fatal(err)
	}
	for i, prompt := range task.Prompts {
		if i%len(stages) != 0 {
			if err := runner.Close(ctx); err != nil {
				t.Fatal(err)
			}
			runner = longRunner(t, st, task, model, stages[i%len(stages)])
		}
		result, err := runner.Run(ctx, host.RunRequest{SessionID: s.ID, Prompt: prompt})
		if err != nil || result.Result.Status != core.RunStatusCompleted {
			t.Fatalf("Run %d on %s: %v (%s)", i+1, runner.Instance(), err, result.Result.Status)
		}
		if afterRun != nil {
			afterRun(runner, s.ID)
		}
	}
	return s.ID, log.all()
}

// segmentTexts collects, as JSON, the Messages of every Segment the log holds,
// merged and merged away alike: the bytes a request may carry as a Segment's.
func segmentTexts(t *testing.T, st store.Store, id string) map[string]bool {
	t.Helper()
	events, err := store.StoredEvents(context.Background(), st.Records, id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, event := range events {
		if closed, ok := event.(core.SegmentClosed); ok {
			for _, message := range core.ForModel(closed.Segment.Messages) {
				out[string(jsonOf(t, message))] = true
			}
		}
	}
	return out
}

// leadingSegments returns the JSON of the Messages a request opens with that
// are a Segment's.
func leadingSegments(t *testing.T, request models.ModelRequest, segments map[string]bool) []string {
	t.Helper()
	var out []string
	for _, message := range request.Messages {
		b := string(jsonOf(t, message))
		if !segments[b] {
			break
		}
		out = append(out, b)
	}
	return out
}

func startsWith(list, prefix []string) bool {
	if len(prefix) > len(list) {
		return false
	}
	for i := range prefix {
		if list[i] != prefix[i] {
			return false
		}
	}
	return true
}

// TestRequestOnlyGrowsAtItsEndAcrossCompactions checks that the prefix holds
// where the Session compacts. The long_session task is played as several Runs
// that move between instances and reloads, with compactions mid-Run and merges.
// Every request keeps the instruction, the options and the cache key of the one
// before it, and starts with its Messages, byte for byte, except where a
// compaction or a merge came between them. At such a pair, the Segments the
// request opened with keep their bytes: the new request opens with all of them
// and one more, or, after a merge, with the merged Segment and then the
// Segments that were left, as they were.
func TestRequestOnlyGrowsAtItsEndAcrossCompactions(t *testing.T) {
	t.Parallel()
	for _, recap := range []bool{false, true} {
		t.Run(fmt.Sprintf("recap=%t", recap), func(t *testing.T) {
			t.Parallel()
			task := reftasks.LongSession(reftasks.LongSessionConfig{Turns: compactingTurns, PerRun: 10, ResultBytes: 4096, Window: 32_000, Recap: recap})
			st := testkit.MemStore()
			id, sent := playLongAcross(t, st, task, nil)
			final, err := store.Open(context.Background(), st.Records, id)
			if err != nil {
				t.Fatal(err)
			}
			closings, merges := 0, 0
			for _, c := range final.Compactions() {
				if len(c.Merged) > 0 {
					merges++
				} else {
					closings++
				}
			}
			if closings < 10 || merges < 1 {
				t.Fatalf("%d closings and %d merges: the play must compact and merge", closings, merges)
			}
			segments := segmentTexts(t, st, id)
			// The requests that ask for a Recap are not Turns: they are the Context
			// with an ask after it, and their own options.
			var requests []models.ModelRequest
			for _, request := range decodeRequests(t, sent) {
				last := models.TextOf(request.Messages[len(request.Messages)-1])
				if !itext.IsRecapAsk(last) {
					requests = append(requests, request)
				}
			}
			breaks, mergedBreaks := 0, 0
			for n := 1; n < len(requests); n++ {
				prev, next := requests[n-1], requests[n]
				pair := fmt.Sprintf("requests %d and %d", n, n+1)
				// The system part is the same before and after the first Segment.
				if prev.SystemInstructions != next.SystemInstructions {
					t.Errorf("%s: system instruction changed", pair)
				}
				if !bytes.Equal(jsonOf(t, prev.Sampling), jsonOf(t, next.Sampling)) || prev.CacheKey != next.CacheKey {
					t.Errorf("%s: options or cache key changed", pair)
				}
				extends := len(next.Messages) >= len(prev.Messages)
				for i := 0; extends && i < len(prev.Messages); i++ {
					extends = bytes.Equal(jsonOf(t, core.ForModel(prev.Messages[i:i+1])), jsonOf(t, core.ForModel(next.Messages[i:i+1])))
				}
				if extends {
					if !bytes.Equal(jsonOf(t, prev.Tools), jsonOf(t, next.Tools)) {
						t.Errorf("%s: Tools changed with no compaction", pair)
					}
					continue
				}
				// A compaction or a merge came between the two.
				breaks++
				before, after := leadingSegments(t, prev, segments), leadingSegments(t, next, segments)
				switch {
				case startsWith(after, before):
					// Closing a Segment: the Segments before keep their bytes.
				default:
					// A merge: the merged Segment first, then the Segments that
					// were left, as they were.
					mergedBreaks++
					// The smallest suffix of the old Segments that the new request
					// opens with, after the merged one: it must not be empty.
					kept := len(before) + 1
					for j := len(before); j >= 1 && len(after) > 0; j-- {
						if startsWith(after[1:], before[j:]) {
							kept = j
						}
					}
					if len(after) == 0 || !strings.Contains(after[0], `segment n=\"1-`) || kept >= len(before) {
						t.Errorf("%s: the Segments before did not keep their bytes\nbefore: %d Segments\n after: %d Segments, first %.120s",
							pair, len(before), len(after), strings.Join(after[:min(1, len(after))], ""))
					}
				}
			}
			if breaks == 0 || breaks > closings+merges || mergedBreaks == 0 {
				t.Fatalf("%d pairs changed (%d by a merge) for %d closings and %d merges", breaks, mergedBreaks, closings, merges)
			}
			t.Logf("%d request pairs, %d of them across a compaction (%d across a merge)", len(requests)-1, breaks, mergedBreaks)
		})
	}
}

// TestSameRecordSameRequestAcrossCompactions checks that the same Record gives
// the same request where the Session compacts. At the end of every Run of the
// long_session task, the Session is inspected by the instance that ran it, by
// the other instance, and by a new Runner after a reload; the three requests
// are the same bytes, whether the Record's last Checkpoint is a compaction, a
// merge, or neither.
func TestSameRecordSameRequestAcrossCompactions(t *testing.T) {
	t.Parallel()
	for _, recap := range []bool{false, true} {
		t.Run(fmt.Sprintf("recap=%t", recap), func(t *testing.T) {
			t.Parallel()
			task := reftasks.LongSession(reftasks.LongSessionConfig{Turns: compactingTurns, PerRun: 10, ResultBytes: 4096, Window: 32_000, Recap: recap})
			st := testkit.MemStore()
			model := windowedLogging{inner: task.Model, window: task.Window, log: &requestLog{}}
			compared := 0
			check := func(runner *host.Runner, id string) {
				ctx := context.Background()
				live, err := runner.Inspect(ctx, id, host.InspectConfig{})
				if err != nil {
					t.Fatal(err)
				}
				want := jsonOf(t, live.Request)
				views := map[string]*host.Runner{
					"the other instance":      longRunner(t, st, task, model, "other"),
					"a new Runner (a reload)": longRunner(t, st, task, model, runner.Instance()),
				}
				for name, view := range views {
					report, err := view.Inspect(ctx, id, host.InspectConfig{})
					_ = view.Close(ctx)
					if err != nil {
						t.Fatal(err)
					}
					if got := jsonOf(t, report.Request); !bytes.Equal(got, want) {
						t.Fatalf("Run %d: %s builds another request\n got: %.300s\nwant: %.300s", compared+1, name, got, want)
					}
				}
				compared++
			}
			id, _ := playLongAcross(t, st, task, check)
			final, err := store.Open(context.Background(), st.Records, id)
			if err != nil {
				t.Fatal(err)
			}
			merged := false
			for _, c := range final.Compactions() {
				merged = merged || len(c.Merged) > 0
			}
			if compared != len(task.Prompts) || len(final.Compactions()) < 10 || !merged {
				t.Fatalf("compared %d Runs of %d, %d compactions, merged %t", compared, len(task.Prompts), len(final.Compactions()), merged)
			}
		})
	}
}

// TestToolListHoldsAcrossACompaction checks the prefix on the tool_search task
// with an explicit compaction after Run 5: the compaction is the one pair where
// the earlier Messages do not come first, and the tool list keeps its bytes
// there as in every other pair.
func TestToolListHoldsAcrossACompaction(t *testing.T) {
	ctx := context.Background()
	st := testkit.MemStore()
	id, sent := playAcross(t, st, reftasks.ToolSearchTask(), playOptions{compactAfter: 5})
	final, err := store.Open(ctx, st.Records, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Compactions()) != 1 {
		t.Fatalf("%d compactions, want 1", len(final.Compactions()))
	}
	requests := decodeRequests(t, sent)
	rewritten := 0
	for n := 1; n < len(requests); n++ {
		prev, next := requests[n-1], requests[n]
		pair := fmt.Sprintf("requests %d and %d", n, n+1)
		if !bytes.Equal(jsonOf(t, prev.Tools), jsonOf(t, next.Tools)) {
			t.Errorf("%s: Tools changed", pair)
		}
		if len(next.Messages) < len(prev.Messages) || !bytes.Equal(jsonOf(t, prev.Messages), jsonOf(t, next.Messages[:len(prev.Messages)])) {
			rewritten++
		}
	}
	if rewritten != 1 {
		t.Fatalf("%d pairs rewrite earlier Messages, want the one at the compaction", rewritten)
	}
}
