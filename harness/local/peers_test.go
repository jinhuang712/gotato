package local_test

import (
	"context"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// spokenModel replies with the pieces a test says, as the test says them.
type spokenModel struct{ says chan models.ModelEvent }

func (m spokenModel) Stream(context.Context, models.ModelRequest) (models.ModelStream, error) {
	return m, nil
}
func (m spokenModel) Config() models.ModelConfig { return models.ModelConfig{} }
func (m spokenModel) Close() error               { return nil }
func (m spokenModel) Recv(ctx context.Context) (models.ModelEvent, error) {
	select {
	case event, open := <-m.says:
		if !open {
			return models.ModelEvent{}, io.EOF
		}
		return event, nil
	case <-ctx.Done():
		return models.ModelEvent{}, ctx.Err()
	}
}

// say is one piece of a reply.
func (m spokenModel) say(text string) {
	m.says <- models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: text}
}

// sideBySide serves two harnesses on the same directories, each on a socket
// the other knows, as two Daemons of one desk are. The first runs the model
// older, and the second the model newer.
func sideBySide(t *testing.T, older, newer models.Model) (first, second *served, workspace string) {
	t.Helper()
	// A socket's path has a limit that t.TempDir passes.
	run, err := os.MkdirTemp("/tmp", "gp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	cfg, workspace := desk(t, older)
	sockets := []string{filepath.Join(run, "a.sock"), filepath.Join(run, "b.sock")}
	desks := make([]*served, len(sockets))
	for i, model := range []models.Model{older, newer} {
		own := cfg
		own.NewModel = func(string, string) (models.Model, error) { return model, nil }
		own.Peers = func() []string { return sockets[1-i : 2-i] }
		l, err := local.New(own)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		listener, err := net.Listen("unix", sockets[i])
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewUnstartedServer(l.Handler())
		_ = server.Listener.Close()
		server.Listener = listener
		server.Start()
		desks[i] = &served{t: t, local: l, server: server, client: client.New(client.Config{Socket: sockets[i]})}
		t.Cleanup(desks[i].close)
	}
	return desks[0], desks[1], workspace
}

// seen is what a Watch of a Session delivered.
type seen struct {
	mu     sync.Mutex
	events []core.Event
	states []client.ConnState
}

// follow watches the Session through a Client until the test ends.
func follow(t *testing.T, c *client.Client, session string) *seen {
	t.Helper()
	s := &seen{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Watch(ctx, session, client.Watcher{
			Apply: func(e core.Event) { s.mu.Lock(); s.events = append(s.events, e); s.mu.Unlock() },
			State: func(state client.ConnState, _ error) { s.mu.Lock(); s.states = append(s.states, state); s.mu.Unlock() },
		})
	}()
	t.Cleanup(func() { cancel(); <-done })
	return s
}

// text is the text of the pieces of replies seen so far.
func (s *seen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var text strings.Builder
	for _, event := range s.events {
		if delta, ok := event.(core.TextDelta); ok {
			text.WriteString(delta.Text)
		}
	}
	return text.String()
}

// starts counts the Runs seen so far.
func (s *seen) starts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, event := range s.events {
		if _, ok := event.(core.RunStarted); ok {
			count++
		}
	}
	return count
}

// ends are how the Runs seen so far ended.
func (s *seen) ends() []core.RunStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ends []core.RunStatus
	for _, event := range s.events {
		if ended, ok := event.(core.RunEnded); ok {
			ends = append(ends, ended.Status)
		}
	}
	return ends
}

// lost reports whether the connection was ever lost.
func (s *seen) lost() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.states, func(state client.ConnState) bool { return state != client.ConnStateConnected })
}

// running reports whether the list of c shows the Session at work.
func running(t *testing.T, c *client.Client, session string) bool {
	t.Helper()
	sessions, err := c.Sessions(context.Background())
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	return slices.ContainsFunc(sessions, func(s contract.SessionInfo) bool { return s.ID == session && s.Running })
}

// A Client of one Daemon sees and drives a Run of the other: the list shows
// it, the reply arrives as it is written, a message reaches the Run, and Stop
// ends it. The next message runs in the Client's own Daemon, whose model is
// told of the stop once. The Client's connection is never lost, and following
// the Run holds no lease on the Daemon that ran it.
func TestAClientFollowsARunOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	older, newer := spokenModel{make(chan models.ModelEvent)}, testkit.NewFakeModel(testkit.Text("from the new one"))
	first, second, workspace := sideBySide(t, older, newer)
	session, err := first.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// The stream is open before the Run starts, so it has to move.
	watched := follow(t, second.client, session.ID)
	testkit.Eventually(t, "the stream to open", func() bool { watched.mu.Lock(); defer watched.mu.Unlock(); return len(watched.states) > 0 })

	if err := first.client.Prompt(ctx, session.ID, contract.Prompt{Text: "hello"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if !running(t, second.client, session.ID) {
		t.Error("the list of the other Daemon shows the conversation as idle")
	}
	testkit.Eventually(t, "the stream to move", func() bool { watched.mu.Lock(); defer watched.mu.Unlock(); return len(watched.states) > 1 })
	// A stream skips the pieces written while it still reads what is stored, so the reply goes on until one arrives.
	testkit.Eventually(t, "the reply as it is written", func() bool { older.say("more "); return watched.text() != "" })
	older.say("last")
	testkit.Eventually(t, "the next piece", func() bool { return strings.HasSuffix(watched.text(), "more last") })
	sent, err := second.client.Send(ctx, session.ID, contract.Message{Kind: contract.MessageSteer, Text: "also this"})
	if err != nil || !sent.Queued {
		t.Errorf("a message through the other Daemon: %+v, %v, want it queued in the Run", sent, err)
	}
	if err := second.client.Rename(ctx, session.ID, "The renamed one"); err != nil {
		t.Errorf("Rename: %v", err)
	}
	if sessions, err := second.client.Sessions(ctx); err != nil || len(sessions) != 1 || sessions[0].Title != "The renamed one" {
		t.Errorf("the list after a rename through the other Daemon: %+v, %v", sessions, err)
	}
	if leases := first.local.Leases(); leases.Clients != 0 {
		t.Errorf("%d Clients hold the Daemon, want none", leases.Clients)
	}
	if err := second.client.Abort(ctx, session.ID); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	testkit.Eventually(t, "the Run to end", func() bool { return len(watched.ends()) > 0 })
	testkit.Eventually(t, "both lists to show it idle", func() bool {
		return !running(t, first.client, session.ID) && !running(t, second.client, session.ID)
	})

	second.run(session.ID, "go on", newer, 1)
	testkit.Eventually(t, "the reply of the second Daemon", func() bool { return len(watched.ends()) == 2 })
	if got := watched.ends(); got[0] != core.RunStatusCanceled || got[1] != core.RunStatusCompleted {
		t.Errorf("the Runs ended %v, want canceled and completed", got)
	}
	if watched.lost() {
		t.Errorf("the connection was lost: %v", watched.states)
	}
	request, _ := newer.LastRequest()
	told := 0
	for _, message := range request.Messages {
		if message.Role == models.RoleNotice && strings.HasPrefix(models.TextOf(message), "<system:run_stopped>") {
			told++
		}
	}
	if told != 1 {
		t.Errorf("the model was told of the stop %d times, want once:\n%s", told, asJSON(t, request.Messages))
	}
}

// A background task is listed and stopped through either Daemon, and ends
// with its Session, whichever Daemon deletes it.
func TestATaskOfAnotherDaemonIsListedAndStopped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sleep := contract.BashArgs{Command: "printf output; sleep 60", Background: true}
	older := testkit.NewFakeModel(
		testkit.ToolCalls(call(t, "call-1", contract.ToolBash, sleep), call(t, "call-2", contract.ToolBash, sleep)),
		testkit.Text("started"),
	)
	first, second, workspace := sideBySide(t, older, testkit.NewFakeModel(testkit.Text("unused")))
	session, err := first.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	first.run(session.ID, "start two", older, 2)
	tasks, err := second.client.Tasks(ctx)
	if err != nil || len(tasks) != 2 || !tasks[0].Running || !tasks[1].Running {
		t.Fatalf("the tasks through the other Daemon: %+v, %v, want two that run", tasks, err)
	}
	testkit.Eventually(t, "the output through the other Daemon", func() bool {
		out, err := second.client.TaskOutput(ctx, tasks[0].ID, -4, 0)
		return err == nil && out == contract.TaskOutput{Text: "tput", From: 2, Next: 6, Size: 6, Running: true}
	})
	if _, err := second.client.TaskOutput(ctx, "task-none", 0, 0); !client.IsCode(err, string(models.CodeNotFound)) {
		t.Errorf("the output of a task nobody has: %v, want not_found", err)
	}
	if err := os.Remove(tasks[1].Log); err != nil {
		t.Fatal(err)
	}
	if _, err := second.client.TaskOutput(ctx, tasks[1].ID, 0, 0); !client.IsCode(err, contract.CodeOutputGone) {
		t.Errorf("output that is gone in the other Daemon: %v, want %s", err, contract.CodeOutputGone)
	}
	if err := second.client.StopTask(ctx, tasks[0].ID); err != nil {
		t.Fatalf("StopTask: %v", err)
	}
	if n := first.local.Leases().Tasks; n != 1 {
		t.Errorf("%d tasks run after one was stopped, want 1", n)
	}
	if err := second.client.StopTask(ctx, "task-none"); !client.IsCode(err, string(models.CodeNotFound)) {
		t.Errorf("stop a task nobody has: %v, want not_found", err)
	}
	if err := second.client.Delete(ctx, session.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	testkit.Eventually(t, "the deleted conversation's task to end", func() bool { return first.local.Leases().Tasks == 0 })
}

// A Run goes by what the other Daemon left in the Session: its model is told
// of a model that Daemon changed to, though this Daemon ran the Session before.
func TestARunReadsWhatAnotherDaemonChanged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	older, newer := testkit.NewFakeModel(testkit.Text("one")), testkit.NewFakeModel(testkit.Text("two"))
	first, second, workspace := sideBySide(t, older, newer)
	session, err := first.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	const other = "anthropic/claude-sonnet-5-5"
	first.run(session.ID, "one", older, 1)
	second.prompt(session.ID, contract.Prompt{Text: "two", Model: other}, newer, 1)
	first.run(session.ID, "three", older, 2)
	sessions, err := first.client.Sessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].Model != other {
		t.Errorf("the Session runs on %+v (%v), want the model the other Daemon changed to, %s", sessions, err, other)
	}
	request, _ := older.LastRequest()
	changes := 0
	for _, message := range request.Messages {
		if message.Role == models.RoleNotice && strings.HasPrefix(models.TextOf(message), "<system:model_changed>") {
			changes++
		}
	}
	if changes != 1 {
		t.Errorf("the model was told of %d changes of model, want the one:\n%s", changes, asJSON(t, request.Messages))
	}
}
