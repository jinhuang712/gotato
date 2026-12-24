package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// helperDelay keeps the background helper at work after its parent's first
// Run has ended.
const helperDelay = 300 * time.Millisecond

// spawnCall is a whole Anthropic Messages stream that calls spawn with args.
func spawnCall(args string) string {
	return `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-haiku-5-5","stop_reason":null,"usage":{"input_tokens":3,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"spawn","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":` + fmt.Sprintf("%q", args) + `}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`
}

// backgroundHelper is a fake provider whose model starts one background
// helper, says it waits, and answers from the helper's report.
func backgroundHelper(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := string(raw)
	answer := strings.Replace(reply, "pong", "waiting for the helper", 1)
	switch {
	case strings.Contains(body, "and twice that?"):
		answer = strings.Replace(reply, "pong", "84", 1)
	case strings.Contains(body, "[spawn_callback"):
		answer = strings.Replace(reply, "pong", "the helper found 42", 1)
	case strings.Contains(body, "Spawned session rules"):
		time.Sleep(helperDelay)
		answer = strings.Replace(reply, "pong", "42", 1)
	case !strings.Contains(body, "tool_result"):
		answer = spawnCall(`{"prompt":"find the number","mode":"notify"}`)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, answer)
}

// The command waits for a background helper its conversation started, and
// prints the reply the helper's report led to.
func TestTheCommandWaitsForABackgroundHelper(t *testing.T) {
	fakeProvider(t, backgroundHelper)
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	out, _, err := invoke(ctx, "", "--temporary", "what is the number?")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(out, "the helper found 42") {
		t.Errorf("printed %q, want the reply to the helper's report", out)
	}
}

// Each next prompt of a batch waits for the helpers of the one before it, and
// the Event lines hold the Run a report started, whole.
func TestABatchWaitsForABackgroundHelperBeforeTheNextPrompt(t *testing.T) {
	fakeProvider(t, backgroundHelper)
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	prompts := writePrompts(t, "what is the number?", "and twice that?")
	out, _, err := invoke(ctx, "", "--temporary", "--json", "--prompts", prompts)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	events := eventsOf(t, out)
	var replies []string
	for _, e := range ofKind(events, "text_delta") {
		replies = append(replies, e["text"].(string))
	}
	want := "waiting for the helper|the helper found 42|84"
	if got := strings.Join(replies, "|"); got != want {
		t.Errorf("replies = %q, want %q", got, want)
	}
	if ends := ofKind(events, "run_ended"); len(ends) != 3 {
		t.Errorf("%d run_ended, want 3", len(ends))
	}
	if last := events[len(events)-1]; last["kind"] != "run_ended" {
		t.Errorf("the last Event = %v, want the last run_ended", last["kind"])
	}
}
