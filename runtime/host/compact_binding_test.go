package host_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A model that binds its reasoning to what stood before it refuses the
// reasoning of a kept reply once a Segment stands there, and a provider that
// only passes the model on may know no way to ask for less. The Session goes on
// all the same.
func TestASessionOfAModelThatBindsItsReasoningGoesOnAfterACompaction(t *testing.T) {
	t.Parallel()
	provider := wiretest.New()
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	client, err := wire.New(wire.AnthropicMessages{}, wire.Connection{Endpoint: server.URL + "/v1/messages", APIKey: "k"},
		models.ModelConfig{Name: "claude-sonnet-5-5", Facts: models.ModelFacts{Window: models.WindowUnknown(), ThinkingBinding: true}})
	if err != nil {
		t.Fatal(err)
	}
	agent := profile.AgentProfile{Name: "fake", Model: client}
	runner, err := host.New(host.Config{Store: testkit.MemStore(), Profiles: registry(t, agent), DefaultAgent: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := ""
	for range 3 {
		id = ran(t, runner, id)
	}
	compacted, err := runner.Compact(ctx, id, compaction.CompactConfig{KeepMessages: 2})
	if err != nil || !compacted.Replaced {
		t.Fatalf("compacted = %+v, %v, want the first Runs in a Segment", compacted, err)
	}
	ran(t, runner, id)
}

// ran is the Session of one more Run, which has to complete.
func ran(t *testing.T, runner *host.Runner, id string) string {
	t.Helper()
	result, err := runner.Run(context.Background(), host.RunRequest{SessionID: id, Prompt: "go on [quirk:reasoning]"})
	if err != nil || result.Result.Status != core.RunStatusCompleted {
		t.Fatalf("Run: %+v, %v", result.Result, err)
	}
	return result.SessionID
}
