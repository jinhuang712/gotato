package host_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A request that Run refuses before the Run starts gets the zero response and
// an error that says that nothing ran, whichever layer refused it: here the
// core, which refuses an Agent with two Tools of one ID.
func TestARunRefusedByTheCoreSaysThatNothingRan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	twice := []models.Tool{testkit.DemoEchoTool(), testkit.DemoEchoTool()}
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}, Tools: twice})
	existing, err := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"a new Session": "", "an existing Session": existing.ID} {
		out, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "hi"})
		if out.SessionID != "" || !models.IsCode(err, models.CodeInvalidArgument) || !models.NotRun(err) {
			t.Errorf("Run on %s = %+v, %v (not run %t), want the zero response and invalid_argument, not run", name, out, err, models.NotRun(err))
		}
	}
}
