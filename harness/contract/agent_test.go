package contract_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

func TestAgentEnvelopeRoundTrip(t *testing.T) {
	t.Run("agent_message notify_only", func(t *testing.T) {
		raw := contract.FormatAgentMessage("sess-a", contract.SendExpectNotifyOnly, "build finished")
		if !strings.Contains(raw, "no reply back is needed") {
			t.Fatalf("missing notify_only hint: %q", raw)
		}
		env, ok := contract.ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != contract.AgentEnvelopeMessage || env.From != "sess-a" ||
			env.Expect != contract.SendExpectNotifyOnly || env.Body != "build finished" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("agent_message must_respond", func(t *testing.T) {
		raw := contract.FormatAgentMessage("sess-b", contract.SendExpectMustRespond, "status update?")
		if !strings.Contains(raw, `send(to="sess-b"`) {
			t.Fatalf("missing reply instruction: %q", raw)
		}
		env, ok := contract.ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != contract.AgentEnvelopeMessage || env.From != "sess-b" ||
			env.Expect != contract.SendExpectMustRespond || env.Body != "status update?" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("spawn_callback", func(t *testing.T) {
		raw := contract.FormatSpawnCallback("child-1", "completed", "found 3 matches")
		env, ok := contract.ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != contract.AgentEnvelopeCallback || env.From != "child-1" ||
			env.Status != "completed" || env.Body != "found 3 matches" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("scheduled_run with cron spaces", func(t *testing.T) {
		raw := contract.FormatScheduledPrompt("sched-deadbeef", "0 9 * * 1-5", "check CI status")
		env, ok := contract.ParseAgentEnvelope(raw)
		if !ok {
			t.Fatalf("ParseAgentEnvelope failed for %q", raw)
		}
		if env.Kind != contract.AgentEnvelopeSchedule || env.From != "sched-deadbeef" ||
			env.Status != "0 9 * * 1-5" || env.Body != "check CI status" {
			t.Fatalf("env = %+v", env)
		}
	})

	t.Run("plain user message", func(t *testing.T) {
		for _, msg := range []string{"hello", "[unknown foo=bar]\nhi", "[agent_message from=a]"} {
			if _, ok := contract.ParseAgentEnvelope(msg); ok {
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
		{contract.SpawnModeWait, true},
		{contract.SpawnModeNotify, true},
		{contract.SpawnModeDetach, false},
	}
	for _, tc := range cases {
		if got := (contract.SessionInfo{SpawnMode: tc.mode}).IsHelper(); got != tc.want {
			t.Errorf("mode %q: IsHelper() = %v, want %v", tc.mode, got, tc.want)
		}
	}
}
