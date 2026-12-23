package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// {"min_tokens":N} skips a stretch estimated below N and says so; with no
// "keep_messages" the latest Run's Turns stay.
func TestCompactTakesMinTokensAndKeepsTheLatestRun(t *testing.T) {
	ctx := context.Background()
	runner, err := host.New(workload.WithAgents(host.Config{Store: memStore()}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo"}}...))
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, prompt := range []string{"one", "two", "three"} {
		result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Agent: "echo", Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		id = result.SessionID
	}
	server := httptest.NewServer(httpapi.New(runner))
	defer server.Close()
	decode := func(body []byte) map[string]any {
		var out map[string]any
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
		return out
	}
	status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", map[string]any{"min_tokens": 100000})
	skipped := decode(body)
	if status != http.StatusOK || skipped["replaced"] != false || skipped["reason"] != "below_min_tokens" || skipped["messages_after"] != float64(6) {
		t.Fatalf("below min_tokens = %d %v", status, skipped)
	}
	if status, _ = call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", map[string]any{"min_tokens": -1}); status != http.StatusBadRequest {
		t.Fatalf("a negative min_tokens = %d, want 400", status)
	}
	status, body = call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", map[string]any{"min_tokens": 1})
	done := decode(body)
	if status != http.StatusOK || done["replaced"] != true || done["messages_after"] != float64(6) {
		t.Fatalf("compact = %d %v", status, done)
	}
	if compaction, _ := done["compaction"].(map[string]any); compaction["segment"] != float64(1) || compaction["recap"] != "none" || compaction["replaced_messages"] != float64(4) {
		t.Fatalf("compaction = %v", done["compaction"])
	}
}

// The compact route says when it merged the oldest Segments.
func TestCompactAnswersWithTheMergeOfTheOldestSegments(t *testing.T) {
	ctx := context.Background()
	runner, err := host.New(workload.WithAgents(host.Config{Store: memStore()}, []profile.AgentProfile{{
		Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo", Compact: compaction.Compactor{CompactPolicy: compaction.CompactPolicy{SegmentBudgetTokens: 1}},
	}}...))
	if err != nil {
		t.Fatal(err)
	}
	var id string
	run := func(prompts ...string) {
		for _, prompt := range prompts {
			result, err := runner.Run(ctx, host.RunRequest{SessionID: id, Agent: "echo", Prompt: prompt})
			if err != nil {
				t.Fatal(err)
			}
			id = result.SessionID
		}
	}
	server := httptest.NewServer(httpapi.New(runner))
	defer server.Close()
	compact := func() map[string]any {
		status, body := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", map[string]any{})
		var out map[string]any
		if err := json.Unmarshal(body, &out); err != nil || status != http.StatusOK {
			t.Fatalf("compact = %d %s (%v)", status, body, err)
		}
		return out
	}
	run("one", "two", "three")
	if first := compact(); first["replaced"] != true || first["merge"] != nil {
		t.Fatalf("the first compaction: %v", first)
	}
	run("four", "five")
	second := compact()
	merge, _ := second["merge"].(map[string]any)
	if second["replaced"] != true || merge["merged"] != true || merge["recap"] != "digest" || len(merge["replaced"].([]any)) != 2 {
		t.Fatalf("the second compaction: %v", second)
	}
}
