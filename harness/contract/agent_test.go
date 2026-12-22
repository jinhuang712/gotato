package contract

import (
	"strings"
	"testing"
)

func TestAgentEnvelopeRoundTrip(t *testing.T) {
	t.Run("agent_message notify_only", func(t *testing.T) {
		raw := FormatAgentMessage("sess-a", SendExpectNotifyOnly, "build finished")
		if !strings.Contains(raw, "no reply back is needed") {
			t.Fatalf("missing notify_only hint: %q", raw)
		}
		env, ok := ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != AgentEnvelopeMessage || env.From != "sess-a" ||
			env.Expect != SendExpectNotifyOnly || env.Body != "build finished" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("agent_message must_respond", func(t *testing.T) {
		raw := FormatAgentMessage("sess-b", SendExpectMustRespond, "status update?")
		if !strings.Contains(raw, `send(to="sess-b"`) {
			t.Fatalf("missing reply instruction: %q", raw)
		}
		env, ok := ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != AgentEnvelopeMessage || env.From != "sess-b" ||
			env.Expect != SendExpectMustRespond || env.Body != "status update?" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("agent_message with a waiting sender", func(t *testing.T) {
		raw := FormatAgentRequest("sess-c", "TOKEN7", "which port?")
		if want := `send(to="sess-c", reply_to="TOKEN7", message=...)`; !strings.Contains(raw, want) {
			t.Fatalf("missing the exact reply call %s: %q", want, raw)
		}
		env, ok := ParseAgentEnvelope(raw)
		want := AgentEnvelope{
			Kind: AgentEnvelopeMessage, From: "sess-c", Expect: SendExpectMustRespond, ReplyTo: "TOKEN7", Body: "which port?",
		}
		if !ok || env != want {
			t.Fatalf("env = %+v ok=%v, want %+v", env, ok, want)
		}
	})

	t.Run("agent_message without a waiting sender names no reply_to", func(t *testing.T) {
		raw := FormatAgentMessage("sess-d", SendExpectMustRespond, "status update?")
		if env, _ := ParseAgentEnvelope(raw); env.ReplyTo != "" || strings.Contains(raw, "reply_to") {
			t.Fatalf("env = %+v raw = %q, want no reply_to", env, raw)
		}
	})

	t.Run("spawn_callback", func(t *testing.T) {
		raw := FormatSpawnCallback("child-1", "completed", "found 3 matches")
		env, ok := ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != AgentEnvelopeCallback || env.From != "child-1" ||
			env.Status != "completed" || env.Body != "found 3 matches" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("scheduled_run with cron spaces", func(t *testing.T) {
		raw := FormatScheduledPrompt("sched-deadbeef", "0 9 * * 1-5", "check CI status")
		env, ok := ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != AgentEnvelopeSchedule || env.From != "sched-deadbeef" ||
			env.Status != "0 9 * * 1-5" || env.Body != "check CI status" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("plain user message", func(t *testing.T) {
		for _, msg := range []string{"hello", "[unknown foo=bar]\nhi", "[agent_message from=a]"} {
			if _, ok := ParseAgentEnvelope(msg); ok {
				t.Fatalf("ParseAgentEnvelope(%q) = true, want false", msg)
			}
		}
	})
}

func TestSessionInfoIsHelper(t *testing.T) {
	cases := []struct {
		mode string
		want bool
	}{
		{"", false},
		{SpawnModeWait, true},
		{SpawnModeNotify, true},
		{SpawnModeDetach, false},
	}
	for _, tc := range cases {
		if got := (SessionInfo{SpawnMode: tc.mode}).IsHelper(); got != tc.want {
			t.Errorf("mode %q: IsHelper() = %v, want %v", tc.mode, got, tc.want)
		}
	}
}
