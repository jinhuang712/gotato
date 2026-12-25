package host_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
)

// A Recap can take a minute, so whoever follows the Session is told that a
// compaction runs while it runs, in a Run and between two.
func TestACompactionIsToldOfWhileItsRecapIsWritten(t *testing.T) {
	t.Parallel()
	policy := compaction.Compactor{Recap: compaction.ModelRecap{}}
	tight := policy
	tight.CeilingTokens = 1
	for name, compact := range map[string]func(*host.Runner, string) error{
		"between two Runs": func(r *host.Runner, id string) error {
			_, err := r.Compact(context.Background(), id, compaction.CompactConfig{})
			return err
		},
		"in a Run": func(r *host.Runner, id string) error {
			_, err := r.Run(context.Background(), host.RunRequest{SessionID: id, Agent: "tight", Prompt: "four"})
			if models.IsCode(err, models.CodeLimitExceeded) {
				// A ceiling of one token can never be met, so the Run ends after its compaction.
				return nil
			}
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asked, goOn := make(chan struct{}), make(chan struct{})
			model := testkit.NewFuncModel(func(_ context.Context, request models.ModelRequest) (testkit.Script, error) {
				if !isAsk(request) {
					return testkit.Text("ok"), nil
				}
				close(asked)
				<-goOn
				return testkit.Text(agentRecap), nil
			})
			runner, st := newRunnerWith(t, func(cfg *host.Config) { cfg.Warm = host.WarmPolicy{NoIdleCompaction: true} },
				profile.AgentProfile{Name: "ops", Model: model, Compact: policy}, profile.AgentProfile{Name: "tight", Model: model, Compact: tight})
			id := runThree(t, runner)
			ended := make(chan error, 1)
			go func() { ended <- compact(runner, id) }()
			testkit.Receive(t, "the request for a Recap", asked)
			told := storedKinds(t, st, id)
			close(goOn)
			if err := testkit.Receive(t, "the end of the compaction", ended); err != nil {
				t.Fatal(err)
			}
			if last := told[len(told)-1]; last != core.EventKindCompactionStarted {
				t.Errorf("while the Recap is written the last Event is %s, want %s", last, core.EventKindCompactionStarted)
			}
		})
	}
}
