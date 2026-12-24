package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/models/catalog"
)

// runCommand runs the command where keyVariable holds a key and no other
// variable is set.
func runCommand(t *testing.T, args ...string) (int, workload.Report, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr, func(name string) string {
		if name == keyVariable {
			return "test"
		}
		return ""
	})
	var report workload.Report
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("stdout is not a report: %v\n%s", err, stdout.String())
		}
	}
	return code, report, stderr.String()
}

func TestFakeRunPrintsTheReport(t *testing.T) {
	code, report, stderr := runCommand(t, "-tasks", "lookup,tool_error", "-plays", "3", "-concurrency", "2")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if report.Model != "fake" || report.Plays != 3 || len(report.Tasks) != 2 || report.Tasks[0].Task != "lookup" {
		t.Fatalf("report = %+v", report)
	}
	for _, task := range report.Tasks {
		if task.Passed != 3 || task.ContextTurns != task.Turns {
			t.Fatalf("%s: %+v", task.Task, task)
		}
	}
}

// An interrupt is no failure of a goal, so the command exits as on an error.
func TestAnInterruptedRunExitsOnAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr strings.Builder
	code := run(ctx, []string{"-tasks", "lookup"}, &stdout, &stderr, func(string) string { return "" })
	if code != exitError || stdout.String() != "" || !strings.Contains(stderr.String(), "canceled") {
		t.Errorf("exit %d, printed %q and %q", code, stdout.String(), stderr.String())
	}
}

// The long_session tasks play 2,000 Turns, so they run only when named; the
// reference workload does not hold them.
func TestTheLongSessionTasksRunOnlyWhenNamed(t *testing.T) {
	all, err := selectTasks("")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range all {
		if strings.HasPrefix(task.Name, "long_session") {
			t.Errorf("the default workload holds %s", task.Name)
		}
	}
	named, err := selectTasks("long_session_recap, long_session")
	if err != nil || len(named) != 2 || named[0].Name != "long_session_recap" || named[1].Name != "long_session" || named[0].Window != 128_000 || !named[0].Recap || named[1].Recap {
		t.Fatalf("selectTasks = %+v, %v", named, err)
	}
	if _, err := selectTasks("long_sessions"); err == nil || !strings.Contains(err.Error(), "long_session_recap") {
		t.Errorf("an unknown task does not list the long tasks: %v", err)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-tasks", "nope"},
		{"-price", "3"},
		{"-price", "3,x"},
		{"-plays", "0"},
		{"extra"},
	} {
		if code, _, _ := runCommand(t, args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
}

// A live run says what is missing: the file, the provider, the model or the key.
func TestALiveRunSaysWhatItIsMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"-live", "mine/local-model", "-catalog", missing}, exitError, missing},
		{[]string{"-live", "nobody/model"}, exitUsage, `no provider "nobody"`},
		{[]string{"-live", "opencode-go/nothing"}, exitUsage, "no such model"},
		{[]string{"-live", "opencode-go/deepseek-v4.1-flash"}, exitError, "OPENCODE_API_KEY"},
	} {
		if code, _, stderr := runCommand(t, tc.args...); code != tc.code || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: exit %d, %q; want exit %d and %q", tc.args, code, stderr, tc.code, tc.want)
		}
	}
}

// TestLiveRunAgainstALocalProvider plays the lookup task through the real
// model bridge against a local server that speaks the chat completions wire API:
// it asks for orders.lookup, then answers from the tool result, and reports
// usage with cached tokens the way a provider does.
func TestLiveRunAgainstALocalProvider(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		usage := `"usage":{"prompt_tokens":1000,"completion_tokens":20,"total_tokens":1020,"prompt_tokens_details":{"cached_tokens":600}}`
		if request.Messages[len(request.Messages)-1].Role == "tool" {
			_, _ = w.Write([]byte(`data: {"choices":[{"delta":{"content":"Order 42 has shipped."}}]}` + "\n\n"))
			_, _ = w.Write([]byte(`data: {"choices":[{"delta":{},"finish_reason":"stop"}],` + usage + "}\n\n"))
		} else {
			_, _ = w.Write([]byte(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-1","function":{"name":"orders_lookup","arguments":"{\"id\":\"42\"}"}}]}}]}` + "\n\n"))
			_, _ = w.Write([]byte(`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}],` + usage + "}\n\n"))
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer provider.Close()

	atModel := live(t, catalog.WireChatCompletions, provider.URL+"/v1/chat/completions")
	code, report, stderr := runCommand(t, append(atModel, "-tasks", "lookup", "-price", "3,15,0.3")...)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	lookup := report.Tasks[0]
	if report.Model != "mine/local-model" || lookup.Passed != 1 || lookup.ToolCalls != 1 || lookup.Usage.InputTokens != 2000 || lookup.Usage.CacheReadTokens != 1200 {
		t.Fatalf("report = %+v", report)
	}
	// 800 uncached input tokens at $3, 1,200 cached at $0.30 and 40 output
	// tokens at $15, per million.
	if want := (800*3 + 1200*0.3 + 40*15) / 1e6; math.Abs(lookup.CostUSD-want) > 1e-12 {
		t.Fatalf("cost = %v, want %v", lookup.CostUSD, want)
	}
	if lookup.CacheHitRate == nil || *lookup.CacheHitRate != 0.6 {
		t.Fatalf("cache hit rate = %v", lookup.CacheHitRate)
	}
	if lookup.Time.ModelMS <= 0 || lookup.ContextMismatches != 0 {
		t.Fatalf("lookup = %+v", lookup)
	}
}

func TestRecapCheckPrintsTheShareBeforeAndAfter(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"-recap-check", "-min-share", "0.8"}, &stdout, &stderr, func(string) string { return "" })
	var report workload.RecapReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("stdout is not a report: %v\n%s", err, stdout.String())
	}
	if code != exitOK || report.Check != "payments" || report.Questions != 5 || report.Before.Share != 1 || report.After.Share != 1 || !report.RecapWritten {
		t.Fatalf("exit %d, report = %+v\n%s", code, report, stderr.String())
	}
	if !strings.Contains(stderr.String(), "answered 5 of 5 before the compaction, 5 of 5 after it") {
		t.Errorf("stderr = %s", stderr.String())
	}
	if code, _, _ := runCommand(t, "-recap-check", "-min-share", "2"); code != exitUsage {
		t.Errorf("-min-share 2 exits %d, want usage", code)
	}
}
