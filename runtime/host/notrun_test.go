package host_test

import (
	"context"
	"errors"
	"strings"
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

// A request that names what nothing is registered under is told the name, in an
// error that errors.Is still matches.
func TestAnUnknownAgentOrTaskIsNamed(t *testing.T) {
	t.Parallel()
	runner, _ := newRunner(t, profile.AgentProfile{Name: "echo", Model: testkit.EchoModel{}})
	for name, tc := range map[string]struct {
		request host.RunRequest
		want    error
	}{
		"agent": {host.RunRequest{Prompt: "hi", Agent: "nobody"}, host.ErrUnknownAgent},
		"task":  {host.RunRequest{Prompt: "hi", Task: "nobody"}, host.ErrUnknownTask},
	} {
		_, err := runner.Run(context.Background(), tc.request)
		if !errors.Is(err, tc.want) || !models.NotRun(err) || !strings.Contains(err.Error(), `"nobody"`) {
			t.Errorf("an unknown %s = %v, want %v with its name, not run", name, err, tc.want)
		}
	}
}
