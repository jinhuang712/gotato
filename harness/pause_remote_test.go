package harness

import (
	"context"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// remoteRun is two Instances on one Store that share no socket. The first runs
// session, whose model call ends once reply is closed.
type remoteRun struct {
	first, second *clusterNode
	session       string
	reply         chan struct{}
}

// newRemoteRun is a remoteRun whose second Instance forwards to the first when
// allowed.
func newRemoteRun(t *testing.T, allowed bool) remoteRun {
	t.Helper()
	shared := newSplitStore()
	reply := make(chan struct{})
	model := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		select {
		case <-reply:
			return testkit.Text("done"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	allow := func(address string) bool { return allowed && strings.HasPrefix(address, "http://127.0.0.1:") }
	first := newClusterNode(t, shared, model, allow)
	second := newClusterNode(t, shared, testkit.NewFakeModel(testkit.Text("unused")), allow)
	info, err := first.client.NewSession(t.Context(), contract.NewSession{Workspace: "cloud-ws"})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.client.Prompt(t.Context(), info.ID, contract.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	testkit.Eventually(t, "the model call", func() bool { return len(model.Requests()) == 1 })
	return remoteRun{first: first, second: second, session: info.ID, reply: reply}
}

// pauseShown is the pause that the Instance shows of a Session at work in it.
func (n *clusterNode) pauseShown(t *testing.T, session string) string {
	t.Helper()
	info, err := n.client.Session(t.Context(), session)
	if err != nil || !info.Running {
		t.Fatalf("Session = %+v, %v, want it running", info, err)
	}
	return info.Pause
}

// A Run of a remote Instance is paused and resumed there by one that may forward
// to it, and goes on as the same Run.
func TestRemoteInstancePausesItsRun(t *testing.T) {
	t.Parallel()
	run := newRemoteRun(t, true)
	first, second, session := run.first, run.second, run.session
	if err := second.client.Pause(t.Context(), session); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if got := first.pauseShown(t, session); got != contract.PausePausing {
		t.Errorf("after the pause the Instance that runs it shows %q", got)
	}
	if err := second.client.Resume(t.Context(), session); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if got := first.pauseShown(t, session); got != "" {
		t.Errorf("after the resume the Instance that runs it shows %q", got)
	}
	close(run.reply)
	testkit.Eventually(t, "the Run to complete", func() bool {
		info, err := first.client.Session(t.Context(), session)
		return err == nil && !info.Running && info.Last != nil && info.Last.Status == string(core.RunStatusCompleted)
	})
}

// One that may not forward says who can pause the Run, and changes nothing.
func TestRemoteInstanceThatIsOutOfReachPausesNothing(t *testing.T) {
	t.Parallel()
	run := newRemoteRun(t, false)
	first, second, session := run.first, run.second, run.session
	for name, call := range map[string]func(context.Context, string) error{"pause": second.client.Pause, "resume": second.client.Resume} {
		if err := call(t.Context(), session); !client.IsCode(err, string(host.CodeNotWriter)) {
			t.Errorf("%s = %v, want not_writer", name, err)
		}
	}
	if got := first.pauseShown(t, session); got != "" {
		t.Errorf("the Instance that runs it shows %q", got)
	}
}
