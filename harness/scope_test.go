package harness

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

func TestSetSessionWorkspaceValidationAndBusyGuard(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	fnModel := testkit.NewFuncModel(func(ctx context.Context, _ models.ModelRequest) (testkit.Script, error) {
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-release:
			return testkit.Text("done"), nil
		case <-ctx.Done():
			return testkit.Script{}, ctx.Err()
		}
	})
	r := newRig(t, testkit.NewFakeModel(), func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return fnModel, nil }
	})
	wsA := t.TempDir()
	wsB := t.TempDir()

	var created contract.SessionInfo
	if code := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: wsA}, &created); code != http.StatusCreated {
		t.Fatalf("create status = %d", code)
	}
	// Empty JSON body must never accidentally detach.
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/workspace", contract.SetSessionWorkspace{}, nil); code != http.StatusBadRequest {
		t.Fatalf("empty body status = %d, want 400", code)
	}
	// Setting both workspace and detach is rejected.
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/workspace", contract.SetSessionWorkspace{Workspace: wsB, Detach: true}, nil); code != http.StatusBadRequest {
		t.Fatalf("conflicting body status = %d, want 400", code)
	}

	// Start a Run; switching workspace while active must return 409 busy.
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/prompt", contract.Prompt{Text: "hold"}, nil); code != http.StatusAccepted {
		t.Fatalf("prompt status = %d", code)
	}
	select {
	case <-started:
	case <-time.After(testkit.HangLimit):
		t.Fatal("timed out waiting for Run to start")
	}
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/workspace", contract.SetSessionWorkspace{Workspace: wsB}, nil); code != http.StatusConflict {
		t.Fatalf("busy scope change status = %d, want 409", code)
	}
	close(release)
	testkit.Eventually(t, "run settled", func() bool { return !r.h.isRunning(created.ID) && !r.h.isAdmitted(created.ID) })

	// Between Runs, switching and detaching both succeed.
	var updated contract.SessionInfo
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/workspace", contract.SetSessionWorkspace{Workspace: wsB}, &updated); code != http.StatusOK {
		t.Fatalf("switch status = %d", code)
	}
	if updated.Workspace != wsB {
		t.Fatalf("workspace = %q, want %q", updated.Workspace, wsB)
	}
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/workspace", contract.SetSessionWorkspace{Detach: true}, &updated); code != http.StatusOK {
		t.Fatalf("detach status = %d", code)
	}
	if updated.Workspace != "" {
		t.Fatalf("workspace after detach = %q, want empty", updated.Workspace)
	}
}

func TestForkDetachWorkspaceCreatesUnboundFork(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	ws := t.TempDir()
	var created contract.SessionInfo
	if code := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: ws}, &created); code != http.StatusCreated {
		t.Fatalf("create status = %d", code)
	}
	var forked contract.SessionInfo
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/fork", contract.Fork{DetachWorkspace: true}, &forked); code != http.StatusCreated {
		t.Fatalf("fork detach status = %d", code)
	}
	if forked.Workspace != "" {
		t.Fatalf("forked workspace = %q, want empty", forked.Workspace)
	}
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/fork", contract.Fork{Workspace: ws, DetachWorkspace: true}, nil); code != http.StatusBadRequest {
		t.Fatalf("fork both status = %d, want 400", code)
	}
}

// A Client that saw a Run end may change the Session's workspace at once: the
// change waits for what the Harness still releases, and is not refused.
func TestSetSessionWorkspaceWaitsForARunThatEnded(t *testing.T) {
	t.Parallel()
	ending, letGo := make(chan struct{}), make(chan struct{})
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), func(cfg *testConfig) {
		cfg.Admitter = funcAdmitter(func(context.Context, host.Admission, host.Load) (func(), error) {
			return func() {
				close(ending)
				<-letGo
			}, nil
		})
	})
	created := r.create(t.TempDir())
	if status, code := r.prompt(created.ID, contract.Prompt{Text: "go"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	select {
	case <-ending:
	case <-time.After(testkit.HangLimit):
		t.Fatal("timed out waiting for the Run to end")
	}
	time.AfterFunc(20*time.Millisecond, func() { close(letGo) })
	target := t.TempDir()
	var updated contract.SessionInfo
	if code := r.do(http.MethodPost, "/daemon/v1/sessions/"+created.ID+"/workspace", contract.SetSessionWorkspace{Workspace: target}, &updated); code != http.StatusOK {
		t.Fatalf("switch right after the Run ended = %d, want 200", code)
	}
	if updated.Workspace != target {
		t.Fatalf("workspace = %q, want %q", updated.Workspace, target)
	}
}
