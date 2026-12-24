package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/wiretest"
)

const testPrice = "1,5,0.1,1.25"

// keyVariable holds the key of the providers of these tests.
const keyVariable = "TEST_GATEWAY_KEY"

// costOf is the cost of usage at testPrice, written out apart from the code
// under test. The providers of these tests write no cache.
func costOf(usage models.Usage) float64 {
	return (float64(usage.InputTokens-usage.CacheReadTokens)*1 + float64(usage.CacheReadTokens)*0.1 + float64(usage.OutputTokens)*5) / 1e6
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// live are the flags of a live run against a model at endpoint, which a
// catalog of its own names.
func live(t *testing.T, wire catalog.Wire, endpoint string) []string {
	t.Helper()
	raw, err := json.Marshal(catalog.Catalog{Providers: map[string]catalog.Provider{"mine": {
		Env: []string{keyVariable}, Wire: wire, Endpoint: endpoint, Models: map[string]catalog.Model{"local-model": {Window: 200_000}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gateway.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"-live", "mine/local-model", "-catalog", path}
}

// logReader is a provider of the chat completions wire API whose model does
// what the prompts of live_long_session ask, from the request alone. It keeps
// the usage it reported for each reply.
type logReader struct {
	noUsage bool

	mu            sync.Mutex
	turns, recaps []models.Usage
	// spent is the cost of all replies, after each of them.
	spent []float64
}

var (
	givenCursor = regexp.MustCompile(`cursor:? ([0-9a-f-]+)`)
	givenWord   = regexp.MustCompile(`closing word: ([a-z0-9-]+)`)
)

func (l *logReader) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(body, &request) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	last := string(request.Messages[len(request.Messages)-1].Content)
	recap := strings.Contains(last, itext.RecapAskPrefix) || strings.Contains(last, itext.MergeRecapAskPrefix)
	delta, finish := map[string]any{"content": "I am lost."}, "stop"
	switch word, cursor := givenWord.FindStringSubmatch(last), givenCursor.FindStringSubmatch(last); {
	case recap:
		delta["content"] = "## What happened\n- logs were read"
	case word != nil:
		delta["content"] = word[1]
	case cursor != nil:
		finish = "tool_calls"
		delta = map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": "call-" + cursor[1],
			"function": map[string]any{"name": "logs_read", "arguments": `{"cursor":"` + cursor[1] + `"}`},
		}}}
	}
	end := map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": finish}}}
	kept := &l.turns
	if recap {
		kept = &l.recaps
	}
	if usage := l.reported(len(body), kept); !l.noUsage {
		end["usage"] = map[string]any{
			"prompt_tokens": usage.InputTokens, "completion_tokens": usage.OutputTokens,
			"prompt_tokens_details": map[string]any{"cached_tokens": usage.CacheReadTokens},
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range []any{map[string]any{"choices": []any{map[string]any{"delta": delta}}}, end} {
		encoded, _ := json.Marshal(event)
		fmt.Fprintf(w, "data: %s\n\n", encoded)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// reported keeps in kept, turns or recaps, and returns the usage of a request
// of n bytes: a token for 4 bytes, half of them cached.
func (l *logReader) reported(n int, kept *[]models.Usage) models.Usage {
	l.mu.Lock()
	defer l.mu.Unlock()
	usage := models.Usage{InputTokens: uint64(n / 4), CacheReadTokens: uint64(n / 8), OutputTokens: 10}
	*kept = append(*kept, usage)
	before := 0.0
	if len(l.spent) > 0 {
		before = l.spent[len(l.spent)-1]
	}
	l.spent = append(l.spent, before+costOf(usage))
	return usage
}

func sameCall(call workload.ModelCall, want models.Usage) bool {
	return call.InputTokens == want.InputTokens && call.CacheReadTokens == want.CacheReadTokens &&
		call.OutputTokens == want.OutputTokens && near(call.CostUSD, costOf(want)) && call.ElapsedMS > 0
}

// live_long_session plays through the HTTP wire with one Tool call a Turn. The
// report gives the call at each Turn it names and every Recap call as the
// provider counted them, and its cost is the sum of every call made.
func TestLiveLongSessionReportsTheProvidersNumbers(t *testing.T) {
	model := &logReader{}
	provider := httptest.NewServer(model)
	defer provider.Close()
	atModel := live(t, catalog.WireChatCompletions, provider.URL+"/v1/chat/completions")

	code, report, stderr := runCommand(t, append(atModel, "-price", testPrice, "-max-cost", "100", "-tasks", "live_long_session", "-turns", "100")...)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	task := report.Tasks[0]
	if task.Passed != 1 || task.Turns != 100 || task.Runs != 5 || task.ToolCalls != 95 || len(task.Failures) != 0 || task.Live == nil {
		t.Fatalf("task = %+v", task)
	}
	calls, all := task.Live, model.spent[len(model.spent)-1]
	if !near(calls.CostUSD, all) || !near(report.SpentUSD, all) || report.StoppedAtMaxCost || task.CostUSD >= calls.CostUSD {
		t.Errorf("the calls cost %v: live %v, spent %v, Turns %v", all, calls.CostUSD, report.SpentUSD, task.CostUSD)
	}
	if len(calls.AtTurn) != 3 {
		t.Fatalf("at_turn = %+v, want Turns 1, 10 and 100", calls.AtTurn)
	}
	for i, turn := range []int{1, 10, 100} {
		if at := calls.AtTurn[i]; at.Turn != turn || !sameCall(at.ModelCall, model.turns[turn-1]) {
			t.Errorf("at Turn %d: %+v, want %+v", turn, at, model.turns[turn-1])
		}
	}
	if len(calls.Compactions) < 3 || len(calls.Compactions) != len(model.recaps) || len(calls.AfterPause) != 0 {
		t.Fatalf("%d compactions, %d Recap calls, after_pause %+v", len(calls.Compactions), len(model.recaps), calls.AfterPause)
	}
	for i, c := range calls.Compactions {
		if c.Recap == nil || !sameCall(*c.Recap, model.recaps[i]) || c.Error != "" || c.TakenOutTokens <= 0 {
			t.Errorf("compaction %d = %+v, want the Recap call %+v", i, c, model.recaps[i])
			continue
		}
		if before, after := model.turns[c.AfterTurn-1], model.turns[c.AfterTurn]; after.InputTokens >= before.InputTokens {
			t.Errorf("compaction %d after Turn %d: the request went from %d to %d tokens", i, c.AfterTurn, before.InputTokens, after.InputTokens)
		}
	}
}

// The cost cap lets no model call start once the calls before it cost more, and
// it plays no later task, also when the provider reports no usage.
func TestMaxCostCoversTheRecapCheck(t *testing.T) {
	code, report, stderr := runCommand(t, "-recap-check", "-price", testPrice, "-max-cost", "1")
	if code != exitOK || report.SpentUSD <= 0 || report.StoppedAtMaxCost {
		t.Fatalf("exit %d, spend %g, stopped %t: %s", code, report.SpentUSD, report.StoppedAtMaxCost, stderr)
	}
	limit := report.SpentUSD / 2
	code, stopped, stderr := runCommand(t, "-recap-check", "-price", testPrice, "-max-cost", fmt.Sprint(limit))
	if code != exitError || !strings.Contains(stderr, "-max-cost") || !stopped.StoppedAtMaxCost || stopped.SpentUSD <= limit || stopped.SpentUSD >= report.SpentUSD {
		t.Fatalf("exit %d, spend %g of %g, stopped %t: %s", code, stopped.SpentUSD, report.SpentUSD, stopped.StoppedAtMaxCost, stderr)
	}
}

func TestMaxCostStopsALiveRun(t *testing.T) {
	const limit = 0.05
	for _, noUsage := range []bool{false, true} {
		model := &logReader{noUsage: noUsage}
		provider := httptest.NewServer(model)
		atModel := live(t, catalog.WireChatCompletions, provider.URL+"/v1/chat/completions")
		code, report, stderr := runCommand(t, append(atModel, "-price", testPrice, "-max-cost", fmt.Sprint(limit), "-tasks", "live_long_session,lookup")...)
		provider.Close()
		if code != exitError || !strings.Contains(stderr, "-max-cost") || !report.StoppedAtMaxCost || report.SpentUSD <= limit || len(report.Tasks) != 1 {
			t.Fatalf("no usage %v: exit %d, report %+v\n%s", noUsage, code, report, stderr)
		}
		task := report.Tasks[0]
		if task.Passed != 0 || len(task.Failures) != 1 || task.Failures[0].Code != "max_cost" || task.Failures[0].Cause != workload.CauseLimit {
			t.Errorf("no usage %v: task = %+v", noUsage, task)
		}
		n := len(model.spent)
		if n < 2 || n > 20 {
			t.Fatalf("no usage %v: %d model calls", noUsage, n)
		}
		if !noUsage && (model.spent[n-1] <= limit || model.spent[n-2] > limit) {
			t.Errorf("the calls cost %v in turn, and the cap is %v", model.spent, limit)
		}
	}
}

// The two idle_return tasks wait out the pause, and report the first request
// after it as the provider counted it: the whole history without the
// compaction, and little of it with the compaction, whose Recap call is
// reported too. The two Sessions share no prefix a provider could cache.
func TestIdleReturnComparesTheFirstRequestAfterAPause(t *testing.T) {
	model := wiretest.New()
	provider := httptest.NewServer(model)
	defer provider.Close()
	atModel := live(t, catalog.WireAnthropicMessages, provider.URL+"/v1/messages")

	const pauseMS = 50
	code, report, stderr := runCommand(t, append(atModel, "-price", testPrice, "-tasks", "idle_return,idle_return_compacted", "-pause", fmt.Sprintf("%dms", pauseMS))...)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	// The requests are the two prompts of the first Session, then the first
	// prompt, the Recap ask and the second prompt of the other.
	requests := model.Requests()
	if len(requests) != 5 || len(report.Tasks) != 2 {
		t.Fatalf("%d requests, report = %+v", len(requests), report)
	}
	sent := func(i int) uint64 { return uint64(len(requests[i].Body)/4 + 1) }
	for i, returned := range []int{1, 4} {
		task := report.Tasks[i]
		if strings.Contains(string(requests[returned].Body), "answer with that closing word alone") {
			t.Errorf("%s instructs the model to report the log's closing word instead of acknowledging the return", task.Task)
		}
		if task.Passed != 1 || task.Time.ElapsedMS < pauseMS || len(task.Live.AfterPause) != 1 {
			t.Fatalf("%s = %+v, live %+v", task.Task, task, task.Live)
		}
		if call := task.Live.AfterPause[0]; call.InputTokens != sent(returned) || !near(call.CostUSD, costOf(call.Usage)) {
			t.Errorf("%s: after the pause %+v, want %d input tokens", task.Task, call, sent(returned))
		}
	}
	if whole, compacted := sent(1), sent(4); whole < 20_000 || compacted > whole/4 {
		t.Errorf("the first request after the pause: %d tokens, compacted %d", whole, compacted)
	}
	plain, compacted := report.Tasks[0].Live, report.Tasks[1].Live
	if len(plain.Compactions) != 0 || len(compacted.Compactions) != 1 {
		t.Fatalf("compactions: %+v and %+v", plain.Compactions, compacted.Compactions)
	}
	// This provider echoes the ask, which is no Recap, and the call is counted all the same.
	if c := compacted.Compactions[0]; c.Recap == nil || c.Recap.InputTokens != sent(3) || c.Error == "" || c.TakenOutTokens < 15_000 {
		t.Errorf("compaction = %+v", c)
	}
	if first, second := fmt.Sprint(requests[0].JSON["messages"])[:60], fmt.Sprint(requests[2].JSON["messages"])[:60]; first == second {
		t.Errorf("both Sessions start with %q", first)
	}
}

// A task that only a real model plays is refused without -live or without a
// price, and so is a cap that could not hold.
func TestTheLiveTasksNeedAPrice(t *testing.T) {
	unpriced := slices.Clip(live(t, catalog.WireChatCompletions, "http://127.0.0.1:1/v1/chat/completions"))
	for _, args := range [][]string{
		{"-tasks", "live_long_session", "-price", testPrice},
		append(unpriced, "-tasks", "live_long_session"),
		append(unpriced, "-tasks", "idle_return"),
		append(unpriced, "-tasks", "idle_return_compacted"),
		{"-max-cost", "1"},
		{"-max-cost", "1", "-recap-check"},
		{"-max-cost", "-1", "-price", testPrice},
		{"-turns", "1"},
		{"-pause", "0s"},
	} {
		if code, _, _ := runCommand(t, args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
}
