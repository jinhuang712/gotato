package http_test

import (
	"context"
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
	runner, err := host.New(workload.WithAgents(host.Config{Store: testkit.MemStore()}, []profile.AgentProfile{{Name: "echo", Model: testkit.EchoModel{}, ModelName: "echo"}}...))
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
	if skipped := compact(t, server, id, map[string]any{"min_tokens": 100000}); skipped.Replaced || skipped.Reason != "below_min_tokens" || skipped.MessagesAfter != 6 {
		t.Fatalf("below min_tokens = %+v", skipped)
	}
	if status, _ := call(t, server, http.MethodPost, "/v1/sessions/"+id+"/compact", map[string]any{"min_tokens": -1}); status != http.StatusBadRequest {
		t.Fatalf("a negative min_tokens = %d, want 400", status)
	}
	done := compact(t, server, id, map[string]any{"min_tokens": 1})
	if !done.Replaced || done.MessagesAfter != 6 || done.Compaction == nil {
		t.Fatalf("compact = %+v", done)
	}
	if c := *done.Compaction; c.Segment != 1 || c.Recap != "none" || c.ReplacedMessages != 4 {
		t.Fatalf("compaction = %+v", c)
	}
}

// The compact route says when it merged the oldest Segments.
func TestCompactAnswersWithTheMergeOfTheOldestSegments(t *testing.T) {
	ctx := context.Background()
	runner, err := host.New(workload.WithAgents(host.Config{Store: testkit.MemStore()}, []profile.AgentProfile{{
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
	run("one", "two", "three")
	if first := compact(t, server, id, nil); !first.Replaced || first.Merge != nil {
		t.Fatalf("the first compaction: %+v", first)
	}
	run("four", "five")
	second := compact(t, server, id, nil)
	if !second.Replaced || second.Merge == nil {
		t.Fatalf("the second compaction: %+v", second)
	}
	if m := *second.Merge; !m.Merged || m.Recap != "digest" || len(m.Replaced) != 2 {
		t.Fatalf("the merge: %+v", m)
	}
}
