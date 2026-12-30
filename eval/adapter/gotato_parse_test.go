package adapter

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// eventsFixture is what the CLI printed in one real trial of the task
// many-edits, with its paths and names rewritten.
const eventsFixture = "testdata/many-edits.events.jsonl"

// A real trial's Events become a trace: a request per reply with its tokens
// and timing, a call per tool call with its raw arguments and how it ended,
// and the Run's end. A request whose reply streamed no text has no time to
// first token, rather than 0.
func TestARealTrialBecomesATrace(t *testing.T) {
	tr := traceOf(t, eventsFixture)
	if len(tr.Requests) != 4 {
		t.Fatalf("requests = %d, want 4", len(tr.Requests))
	}
	first := tr.Requests[0]
	if first.InputTokens != 2692 || first.OutputTokens != 119 || first.CacheReadTokens != 1959 || first.CacheWriteTokens != 729 {
		t.Errorf("the first request's tokens = %d/%d/%d/%d", first.InputTokens, first.OutputTokens, first.CacheReadTokens, first.CacheWriteTokens)
	}
	for i, r := range tr.Requests {
		if r.DurationMS == nil || *r.DurationMS <= 0 {
			t.Errorf("request %d has no duration", i+1)
		}
		streamed := r.Turn >= 3
		if (r.FirstTokenMS != nil) != streamed {
			t.Errorf("request %d (turn %d): time to first token = %v, want one only when it streamed text", i+1, r.Turn, r.FirstTokenMS)
		}
	}
	checkCalls(t, tr.Calls)
	if tr.Final.Status != trace.StatusCompleted || !strings.Contains(tr.Final.Text, "currency") {
		t.Errorf("final = %+v, want a completed Run with its last text", tr.Final)
	}
}

func TestFirstTokenIncludesToolCallOpened(t *testing.T) {
	const id models.MessageID = "reply"
	start := time.Unix(100, 0)
	headerAt := func(ms int) core.Header {
		return core.Header{Time: start.Add(time.Duration(ms) * time.Millisecond)}
	}
	for _, tc := range []struct {
		name   string
		stream []core.Event
		want   float64
	}{
		{"tool only", []core.Event{
			core.ToolCallOpened{Header: headerAt(7), MessageID: id},
		}, 7},
		{"tool before reasoning and text", []core.Event{
			core.ToolCallOpened{Header: headerAt(3), MessageID: id},
			core.ReasoningDelta{Header: headerAt(5), MessageID: id, Text: "thinking"},
			core.TextDelta{Header: headerAt(9), MessageID: id, Text: "working"},
		}, 3},
		{"reasoning before text and tool", []core.Event{
			core.ReasoningDelta{Header: headerAt(2), MessageID: id, Text: "thinking"},
			core.TextDelta{Header: headerAt(4), MessageID: id, Text: "working"},
			core.ToolCallOpened{Header: headerAt(6), MessageID: id},
		}, 2},
		{"text before tool and reasoning", []core.Event{
			core.TextDelta{Header: headerAt(4), MessageID: id, Text: "working"},
			core.ToolCallOpened{Header: headerAt(6), MessageID: id},
			core.ReasoningDelta{Header: headerAt(8), MessageID: id, Text: "thinking"},
		}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []core.Event{core.ReplyStarted{Header: headerAt(0), MessageID: id}}
			events = append(events, tc.stream...)
			events = append(events, core.ReplyEnded{Header: headerAt(10), Message: models.Message{ID: id, Role: models.RoleAssistant}})
			tr := parseGotato(events)
			if len(tr.Requests) != 1 {
				t.Fatalf("requests = %d, want 1", len(tr.Requests))
			}
			got := tr.Requests[0].FirstTokenMS
			if got == nil {
				t.Fatal("time to first token is missing")
			}
			if *got != tc.want {
				t.Errorf("time to first token = %g ms, want %g ms", *got, tc.want)
			}
		})
	}
}

// checkCalls checks the calls of the many-edits fixture.
func checkCalls(t *testing.T, calls []trace.Call) {
	t.Helper()
	var tools []string
	for _, c := range calls {
		tools = append(tools, c.Tool)
		if c.Status != trace.StatusOK || c.Executed == nil || !*c.Executed || c.ResultBytes == nil || c.ElapsedMS == nil {
			t.Errorf("call %s %s: %+v, want an ok call that ran, with its result size and time", c.Tool, c.ID, c)
		}
		if c.ArgumentBytes != len(c.Arguments) || !strings.HasPrefix(c.Arguments, "{") {
			t.Errorf("call %s: arguments %q are not the raw JSON", c.Tool, c.Arguments)
		}
	}
	if !slices.Equal(tools, []string{"bash", "bash", "edit", "bash"}) {
		t.Errorf("tools = %v", tools)
	}
	if !strings.Contains(calls[2].Arguments, `"edits": [`) {
		t.Errorf("the edit call's arguments = %.80s, want its list of edits", calls[2].Arguments)
	}
}

// The trace of a real trial gives its readings: the cost at the trace's
// rates, the cache hit rate, and the counts its task names.
func TestARealTrialGivesItsReadings(t *testing.T) {
	tr := traceOf(t, eventsFixture)
	tr.Env.Rates = &catalog.Rates{Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5}
	manyEdits, err := task.Load(filepath.Join("..", "tasks", "many-edits"))
	if err != nil {
		t.Fatal(err)
	}
	m := metrics.Of(tr, metrics.Verdict{Pass: true}, manyEdits.Counts)
	if m.Requests != 4 || m.ToolCalls != 4 || m.WastedCalls != 0 || m.ToolErrors != 0 || m.FalseCompletion {
		t.Errorf("readings = %+v", m)
	}
	// 10 tokens sent fresh, 14,148 read from the cache, 5,541 written to it, 2,444 out.
	want := (10*1 + 14148*0.1 + 5541*1.25 + 2444*5) / 1e6
	if m.CostUSD == nil || math.Abs(*m.CostUSD-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", m.CostUSD, want)
	}
	if m.CacheHitRate == nil || math.Abs(*m.CacheHitRate-14148.0/19699) > 1e-12 {
		t.Errorf("cache hit rate = %v, want 14148/19699", m.CacheHitRate)
	}
	wantCounts := map[string]int{"edit_calls": 1, "refused_edits": 0, "replace_all_calls": 0}
	for name, n := range wantCounts {
		if m.Counts[name] != n {
			t.Errorf("count %s = %d, want %d", name, m.Counts[name], n)
		}
	}
}

// A cut last line, as a process stopped at its limit may leave, is skipped
// and the Events before it still count.
func TestACutLastLineIsSkipped(t *testing.T) {
	live, err := os.ReadFile(eventsFixture)
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(cut, append(live, []byte(`{"kind":"text_de`)...), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := traceOf(t, cut)
	if len(tr.Requests) != 4 || len(tr.Calls) != 4 || tr.Final.Status != trace.StatusCompleted {
		t.Errorf("trace from cut Events: %d requests, %d calls, final %q", len(tr.Requests), len(tr.Calls), tr.Final.Status)
	}
}

// The parts a context_built tells reach the request of its Turn, each with its
// group, also when it is sent again after its reply broke off. A Turn that tells
// none has none.
func TestTheContextsPartsReachTheNextRequest(t *testing.T) {
	reply := models.Message{ID: "r1", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}
	events := []core.Event{
		core.RunStarted{RunID: "run-1"},
		core.ContextBuilt{RunID: "run-1", Turn: 1, Parts: []core.ContextPart{
			{Kind: core.ContextPartKindInstruction, Tokens: 100},
			{Kind: core.ContextPartKindSegment, Name: "1", Tokens: 40},
			{Kind: core.ContextPartKindToolResult, Name: "bash", Tokens: 60},
		}},
		core.ReplyCutOff{RunID: "run-1", Turn: 1, Message: reply},
		core.ReplyEnded{RunID: "run-1", Turn: 1, Message: reply},
		core.TurnStarted{RunID: "run-1", Turn: 2},
		core.ReplyEnded{RunID: "run-1", Turn: 2, Message: reply},
	}
	tr := parseGotato(events)
	want := []trace.Part{
		{Group: trace.GroupFixed, Kind: "instruction", Tokens: 100},
		{Group: trace.GroupMergeable, Kind: "segment", Name: "1", Tokens: 40},
		{Group: trace.GroupClosable, Kind: "tool_result", Name: "bash", Tokens: 60},
	}
	if len(tr.Requests) != 3 || !slices.Equal(tr.Requests[0].Parts, want) || !slices.Equal(tr.Requests[1].Parts, want) || tr.Requests[2].Parts != nil {
		t.Fatalf("requests = %+v", tr.Requests)
	}
}

func TestCommittedToolResultPartsCountTowardTheNextRequest(t *testing.T) {
	const body = "file contents"
	events := []core.Event{
		core.ToolResultCommitted{CallID: "c1", Status: models.ToolResultStatusOK, Message: models.Message{
			Role:       models.RoleToolResult,
			Parts:      []models.ContentPart{{Kind: models.ContentKindText, Text: body}},
			ToolResult: &models.ToolResult{CallID: "c1"},
		}},
		core.ReplyEnded{Message: models.AssistantMessage("done")},
	}
	tr := parseGotato(events)
	if got := tr.Calls[0].ResultBytes; got == nil || *got != len(body) {
		t.Fatalf("call = %+v, want %d result bytes", tr.Calls[0], len(body))
	}
	if got := tr.Requests[0].ToolResultBytes; got == nil || *got != len(body) {
		t.Fatalf("request = %+v, want %d result bytes", tr.Requests[0], len(body))
	}
}

// Tool results with image or file payloads count their binary bytes alongside
// any caption text in calls[].result_bytes and requests[].tool_result_bytes.
func TestImageAndFileToolResultBytesAreCounted(t *testing.T) {
	img := make([]byte, 4096)
	events := []core.Event{
		core.RunStarted{RunID: "run-1"},
		core.TurnStarted{Turn: 1},
		core.ReplyEnded{Turn: 1, Message: models.Message{
			ID: "a1", Role: models.RoleAssistant,
			ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "view", Arguments: []byte(`{"path":"dash.png"}`)}},
		}},
		core.TurnEnded{Turn: 1},
		core.ToolEnded{Turn: 1, CallID: "c1", ToolID: "view", Status: models.ToolResultStatusOK, Executed: true},
		core.ToolResultCommitted{
			Turn: 1, CallID: "c1", Status: models.ToolResultStatusOK,
			Message: models.Message{
				ID:   "tr1",
				Role: models.RoleToolResult,
				Parts: []models.ContentPart{
					{Kind: models.ContentKindText, Text: "dash.png (800x600)"},
					{Kind: models.ContentKindImage, Data: img, MIMEType: "image/png"},
				},
				ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
			},
		},
		core.TurnStarted{Turn: 2},
		core.ReplyEnded{Turn: 2, Message: models.Message{ID: "a2", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "done"}}}},
		core.TurnEnded{Turn: 2},
	}
	tr := parseGotato(events)
	want := len("dash.png (800x600)") + len(img)
	if len(tr.Calls) != 1 || tr.Calls[0].ResultBytes == nil || *tr.Calls[0].ResultBytes != want {
		t.Fatalf("call result_bytes = %+v, want %d", tr.Calls, want)
	}
	if len(tr.Requests) != 2 || tr.Requests[1].ToolResultBytes == nil || *tr.Requests[1].ToolResultBytes != want {
		t.Fatalf("request 2 tool_result_bytes = %+v, want %d", tr.Requests, want)
	}
}

// The tool ran, but the result committed for the next request is a failure.
func TestCommittedFailureOverridesSuccessfulExecution(t *testing.T) {
	tr := parseGotato([]core.Event{
		core.ToolEnded{CallID: "big", ToolID: "read", Status: models.ToolResultStatusOK, Executed: true},
		core.ToolResultCommitted{CallID: "big", Status: models.ToolResultStatusFailed, Message: models.Message{
			ToolResult: &models.ToolResult{CallID: "big", Status: models.ToolResultStatusFailed, Executed: true},
		}},
	})
	if got := tr.Calls[0]; got.Status != trace.StatusFailed || got.ExecutionStatus != trace.StatusOK || got.Refused() {
		t.Errorf("committed failure counted incorrectly: %+v", got)
	}
}

func TestSpawnToolResultPopulatesSubagentTelemetry(t *testing.T) {
	events := []core.Event{
		core.RunStarted{RunID: "run-1"},
		core.ReplyEnded{RunID: "run-1", Turn: 1, Message: models.Message{
			ID: "a1", Role: models.RoleAssistant,
			ToolCalls: []models.ToolCall{
				{ID: "sp-wait", ToolID: "spawn", Arguments: []byte(`{"prompt":"inspect"}`)},
				{ID: "sp-detach", ToolID: "spawn", Arguments: []byte(`{"prompt":"watch","mode":"detach"}`)},
				{ID: "rd-1", ToolID: "read", Arguments: []byte(`{"path":"a.go"}`)},
			},
		}},
		core.ToolResultCommitted{
			Turn: 1, CallID: "sp-wait", Status: models.ToolResultStatusOK,
			Message: models.Message{
				Role: models.RoleToolResult,
				ToolResult: &models.ToolResult{
					CallID: "sp-wait", Status: models.ToolResultStatusOK,
					Metadata: map[string]string{
						"session_id":         "child-1",
						"spawn_mode":         "wait",
						"run_status":         "completed",
						"spawn_latency_ms":   "28.50",
						"child_turns":        "3",
						"child_tool_calls":   "4",
						"input_tokens":       "12000",
						"output_tokens":      "450",
						"cache_read_tokens":  "9000",
						"cache_write_tokens": "1500",
						"child_peak_tokens":  "4800",
					},
				},
			},
		},
		core.ToolResultCommitted{
			Turn: 1, CallID: "sp-detach", Status: models.ToolResultStatusOK,
			Message: models.Message{
				Role: models.RoleToolResult,
				ToolResult: &models.ToolResult{
					CallID: "sp-detach", Status: models.ToolResultStatusOK,
					Metadata: map[string]string{
						"session_id":       "child-2",
						"spawn_mode":       "detach",
						"spawn_latency_ms": "19.25",
					},
				},
			},
		},
		core.ToolResultCommitted{
			Turn: 1, CallID: "rd-1", Status: models.ToolResultStatusOK,
			Message: models.Message{
				Role: models.RoleToolResult,
				ToolResult: &models.ToolResult{
					CallID: "rd-1", Status: models.ToolResultStatusOK,
					Metadata: map[string]string{"session_id": "ignored"},
				},
			},
		},
	}
	tr := parseGotato(events)
	if len(tr.Calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(tr.Calls))
	}
	got := tr.Calls[0].Subagent
	if got == nil || got.SessionID != "child-1" || got.Mode != "wait" || got.Status != "completed" ||
		got.SpawnLatencyMS == nil || *got.SpawnLatencyMS != 28.5 ||
		got.Turns != 3 || got.ToolCalls != 4 || got.InputTokens != 12000 || got.OutputTokens != 450 ||
		got.CacheReadTokens != 9000 || got.CacheWriteTokens != 1500 || got.PeakInputTokens != 4800 {
		t.Fatalf("wait subagent telemetry = %+v", got)
	}
	detach := tr.Calls[1].Subagent
	if detach == nil || detach.SessionID != "child-2" || detach.Mode != "detach" ||
		detach.SpawnLatencyMS == nil || *detach.SpawnLatencyMS != 19.25 || detach.Turns != 0 {
		t.Fatalf("detach subagent telemetry = %+v", detach)
	}
	if tr.Calls[2].Subagent != nil {
		t.Fatalf("non-spawn call populated Subagent: %+v", tr.Calls[2].Subagent)
	}
}

// A completed reply with usage but no answer must remain distinguishable
// after a trial drops its final text and tool arguments.
func TestTraceDistinguishesAnEmptyReplyFromAFalseClaim(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply models.Message
		empty bool
	}{
		{"empty", models.Message{Usage: models.Usage{OutputTokens: 143}}, true},
		{"whitespace", models.AssistantMessage(" \n\t"), true},
		{"explicit claim", models.AssistantMessage("STATUS: done"), false},
		{"tool", models.Message{ToolCalls: []models.ToolCall{{ID: "call", ToolID: "read"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := parseGotato([]core.Event{
				core.ReplyEnded{Message: tc.reply},
				core.RunEnded{Status: core.RunStatusCompleted},
			})
			if len(tr.Requests) != 1 || tr.Requests[0].EmptyReply != tc.empty {
				t.Fatalf("requests = %+v, want empty reply %v", tr.Requests, tc.empty)
			}
			if !metrics.Of(tr, metrics.Verdict{}, nil).FalseCompletion {
				t.Error("completed Run with a failing check did not count as a false completion")
			}
		})
	}
}
