package harness

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// A new Session's workspace is an existing directory, cleaned and absolute;
// empty is the home directory.
func TestNewSessionWorkspace(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	dir := t.TempDir()
	s := r.create(dir + "/./")
	if s.Workspace != filepath.Clean(dir) {
		t.Errorf("workspace = %q, want %q", s.Workspace, filepath.Clean(dir))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got := r.create("").Workspace; got != home {
		t.Errorf("empty workspace = %q, want %q", got, home)
	}
	missing := filepath.Join(dir, "missing")
	if status := r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: missing}, nil); status != http.StatusBadRequest {
		t.Errorf("missing workspace = %d, want 400", status)
	}
	var parent contract.SessionInfo
	r.do(http.MethodPost, contract.RouteSessions, contract.NewSession{Workspace: dir, Parent: s.ID}, &parent)
	if got := r.session(parent.ID); got.Parent != s.ID || got.Workspace != filepath.Clean(dir) {
		t.Errorf("child = %+v, want parent %s", got, s.ID)
	}
}

func TestNewSessionInitialModelAndEffort(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	const model = "anthropic/claude-opus-5-5"
	const effort = "low"
	var s contract.SessionInfo
	request := contract.NewSession{Workspace: t.TempDir(), Model: "claude-opus-5-5", Effort: effort}
	if status := r.do(http.MethodPost, contract.RouteSessions, request, &s); status != http.StatusCreated {
		t.Fatalf("create = %d, want 201", status)
	}
	if s.Model != model || s.Effort != effort {
		t.Errorf("new session = %s@%s, want %s@%s", s.Model, s.Effort, model, effort)
	}
	events := r.storedOf(s.ID)
	if len(events) == 0 {
		t.Fatal("new session has no events")
	}
	created, ok := events[0].(core.SessionCreated)
	if !ok || created.Metadata[agentKey] != model+"@"+effort {
		t.Errorf("first event = %+v, want SessionCreated with agent %s@%s", events[0], model, effort)
	}
}

func TestNewSessionRejectsInvalidModelOrEffort(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	dir := t.TempDir()
	for _, tc := range []struct {
		name    string
		request contract.NewSession
		message string
	}{
		{"unknown model", contract.NewSession{Workspace: dir, Model: "missing"}, "model missing is not offered"},
		{"unsupported effort", contract.NewSession{Workspace: dir, Effort: "missing"}, "does not take the effort missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var answer errorBody
			status := r.do(http.MethodPost, contract.RouteSessions, tc.request, &answer)
			if status != http.StatusBadRequest || answer.Code != string(models.CodeInvalidArgument) || !strings.Contains(answer.Message, tc.message) {
				t.Errorf("create = %d %+v, want 400 invalid_argument with %q", status, answer, tc.message)
			}
		})
	}
	if got := len(r.list().Sessions); got != 0 {
		t.Errorf("list returned %d Sessions after rejected requests, want none", got)
	}
}

// A Prompt's Model and Effort choose the profile, and stay for the next
// Prompt that names none.
func TestModelAndEffortAreRemembered(t *testing.T) {
	r := newRig(t, testkit.NewFakeModel(testkit.Text("done")), nil)
	s := r.create(t.TempDir())
	if d := r.h.setup().Default; s.Model != d.Model || s.Effort != d.Effort || d.Model == "" {
		t.Errorf("new session %s@%s, want the defaults", s.Model, s.Effort)
	}
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi", Model: "anthropic/claude-opus-5-5", Effort: "low"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "the first run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "again"}); status != http.StatusAccepted {
		t.Fatalf("second prompt = %d", status)
	}
	eventually(t, "the second run", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 2 })
	got := r.session(s.ID)
	if got.Model != "anthropic/claude-opus-5-5" || got.Effort != "low" {
		t.Errorf("session %s@%s, want anthropic/claude-opus-5-5@low", got.Model, got.Effort)
	}
	if agent := r.metadata(s.ID)["gotato.agent"]; agent != "anthropic/claude-opus-5-5@low" {
		t.Errorf("gotato.agent = %q", agent)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.Count(strings.Join(r.chosen, " "), "anthropic/claude-opus-5-5@low") != 1 {
		t.Errorf("models built = %q, want anthropic/claude-opus-5-5@low once", r.chosen)
	}
}

// Sessions stay across two Harnesses on one DataDir.
func TestSessionsAreKeptAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	model := testkit.NewFakeModel(testkit.Text("done"))
	first := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	s := first.create(t.TempDir())
	if err := first.h.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	second := newRig(t, model, func(cfg *testConfig) { cfg.DataDir = dir })
	got := second.session(s.ID)
	if got.Workspace != s.Workspace {
		t.Errorf("workspace after restart = %q, want %q", got.Workspace, s.Workspace)
	}
	if status, _ := second.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt after restart = %d", status)
	}
	eventually(t, "the run", func() bool { return second.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
}

// RouteEvents sends sessions on create, Run start and Run end, and counts
// its Client.
func TestEventsNoticeSessions(t *testing.T) {
	model, release := blocked(testkit.Text("done"))
	r := newRig(t, model, nil)
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.server.URL+contract.RouteEvents, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if got := r.h.Leases().Clients; got != 1 {
		t.Errorf("clients = %d, want 1", got)
	}
	kinds := make(chan string, 64)
	go readNotices(response, kinds)
	s := r.create(t.TempDir())
	expect(t, kinds, contract.NoticeSessions, "on create")
	if status, _ := r.prompt(s.ID, contract.Prompt{Text: "hi"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	expect(t, kinds, contract.NoticeSessions, "on run start")
	drain(kinds)
	release()
	expect(t, kinds, contract.NoticeSessions, "on run end")
	cancel()
	eventually(t, "the client to leave", func() bool { return r.h.Leases().Clients == 0 })
}

// readNotices sends the kind of every frame of an events stream.
func readNotices(response *http.Response, kinds chan<- string) {
	defer close(kinds)
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		if kind, ok := strings.CutPrefix(scanner.Text(), "event: "); ok {
			kinds <- kind
		}
	}
}

// expect waits for a notice of kind.
func expect(t *testing.T, kinds <-chan string, kind, when string) {
	t.Helper()
	timeout := time.After(waitFor)
	for {
		select {
		case got, ok := <-kinds:
			if !ok {
				t.Fatalf("the stream ended with no %s notice %s", kind, when)
			}
			if got == kind {
				return
			}
		case <-timeout:
			t.Fatalf("no %s notice %s", kind, when)
		}
	}
}

// drain drops the notices already sent.
func drain(kinds <-chan string) {
	for {
		select {
		case <-kinds:
		default:
			return
		}
	}
}
