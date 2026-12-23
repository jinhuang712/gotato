//go:build unix

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/daemon"
	"github.com/jinhuang712/gotato/harness/local"
)

// keptSetup makes a short home, whose Unix socket paths fit the system's
// limit, and points the person's models file there at a fake provider. The
// Daemon the command starts is this test binary, shut down and gone when the
// test ends.
func keptSetup(t *testing.T, provider *requests) string {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "gr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	fakeProviderIn(t, provider.ServeHTTP, home)
	t.Cleanup(func() { stopDaemons(t, home) })
	return home
}

// stopDaemons shuts down every Daemon under home and waits for its process to
// be gone.
func stopDaemons(t *testing.T, home string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
	defer cancel()
	for _, socket := range daemon.Sockets(local.DirsOf(home).Run) {
		if err := client.New(client.Config{Socket: socket}).Shutdown(ctx); err != nil {
			t.Errorf("shut down the Daemon on %s: %v", socket, err)
		}
		pid := pidOfSocket(t, socket)
		for syscall.Kill(pid, 0) == nil {
			if ctx.Err() != nil {
				t.Errorf("the Daemon %d is still running", pid)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// pidOfSocket reads the process ID from a Daemon's socket name.
func pidOfSocket(t *testing.T, socket string) int {
	t.Helper()
	name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(socket), "daemon-"), ".sock")
	pid, err := strconv.Atoi(name)
	if err != nil {
		t.Fatalf("the socket %s names no process: %v", socket, err)
	}
	return pid
}

// daemonOf is a Client of the Daemon the command started under home.
func daemonOf(t *testing.T, home string) *client.Client {
	t.Helper()
	c, err := client.Connect(context.Background(), ConnectConfig(home, ""))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// workingDir is the directory the command runs in.
func workingDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// By default the Daemon keeps the conversation: the Session is there, with
// the current directory as its Workspace, after the command ends. --continue
// goes on with the newest such Session that has no Parent, whatever newer
// Sessions of other directories or with a Parent there are, and --resume
// goes on with the one named. Neither prints the Runs before it. --temporary
// leaves no Session behind.
func TestTheDaemonKeepsTheConversation(t *testing.T) {
	provider := &requests{}
	home := keptSetup(t, provider)
	ctx := context.Background()

	out, _, err := invoke(ctx, "", "--model", model, "remember the word kiwi")
	if err != nil || out != "pong\n" {
		t.Fatalf("the first run printed %q with error %v", out, err)
	}
	daemonClient := daemonOf(t, home)
	sessions, err := daemonClient.Sessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].Workspace != workingDir(t) {
		t.Fatalf("sessions = %+v (%v), want the one of this directory", sessions, err)
	}
	first := sessions[0].ID

	// Newer Sessions that --continue must pass by: one of another directory, and a child of the first.
	if _, err := daemonClient.NewSession(ctx, contract.NewSession{Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := daemonClient.NewSession(ctx, contract.NewSession{Workspace: workingDir(t), Parent: first}); err != nil {
		t.Fatal(err)
	}

	out, _, err = invoke(ctx, "", "--continue", "what was the word")
	if err != nil || out != "pong\n" {
		t.Fatalf("--continue printed %q with error %v, want only its own answer", out, err)
	}
	bodies := provider.seen()
	if len(bodies) != 2 || !strings.Contains(bodies[1], "kiwi") {
		t.Fatalf("the request of --continue does not carry the first prompt: %d requests", len(bodies))
	}

	out, _, err = invoke(ctx, "", "--json", "--resume", first, "and again")
	if err != nil {
		t.Fatalf("--resume: %v", err)
	}
	events := eventsOf(t, out)
	if starts, ends := ofKind(events, "run_started"), ofKind(events, "run_ended"); len(starts) != 1 || len(ends) != 1 {
		t.Errorf("--resume printed %d run_started and %d run_ended, want only its own Run", len(starts), len(ends))
	}
	bodies = provider.seen()
	if len(bodies) != 3 || !strings.Contains(bodies[2], "kiwi") || !strings.Contains(bodies[2], "what was the word") {
		t.Errorf("the request of --resume does not carry the conversation: %d requests", len(bodies))
	}

	if _, _, err := invoke(ctx, "", "--temporary", "forget me"); err != nil {
		t.Fatalf("--temporary: %v", err)
	}
	sessions, err = daemonClient.Sessions(ctx)
	if err != nil || len(sessions) != 3 {
		t.Errorf("sessions = %d (%v), want the 3 there were: --temporary adds none", len(sessions), err)
	}
}

// --continue with no conversation of the directory is an error that says so,
// and exit code 1.
func TestContinueWithNoConversationIsAnError(t *testing.T) {
	provider := &requests{}
	keptSetup(t, provider)
	_, _, err := invoke(context.Background(), "", "--continue", "hello")
	if !errors.Is(err, errNoConversation) || exitCode(err) != 1 {
		t.Errorf("error %v with exit code %d, want errNoConversation and 1", err, exitCode(err))
	}
	if n := len(provider.seen()); n != 0 {
		t.Errorf("%d requests were sent, want none", n)
	}
}

// --resume with a Session that does not exist is an error, and nothing is
// sent.
func TestSessionThatDoesNotExistIsAnError(t *testing.T) {
	provider := &requests{}
	keptSetup(t, provider)
	_, _, err := invoke(context.Background(), "", "--resume", "nope", "hello")
	if err == nil || exitCode(err) != 1 || len(provider.seen()) != 0 {
		t.Errorf("error %v with exit code %d and %d requests, want a failure and none sent", err, exitCode(err), len(provider.seen()))
	}
}

// A pipe must work without a subcommand or flags, including when only --json
// is present. Both clients can then resume the resulting conversation.
func TestPipedPromptCanResumeFromAnotherDirectory(t *testing.T) {
	provider := &requests{}
	home := keptSetup(t, provider)
	cmd := Command{}
	run := func(input string, args ...string) string {
		t.Helper()
		var out, notes strings.Builder
		if code := cmd.Execute(args, strings.NewReader(input), &out, &notes); code != 0 || notes.Len() > 0 {
			t.Fatalf("args %q: status %d: %s", args, code, notes.String())
		}
		return out.String()
	}
	if got := run(""); !strings.Contains(got, "usage: gotato ") {
		t.Fatal(got)
	}
	if got := run("keep this conversation\n"); got != "pong\n" {
		t.Fatal(got)
	}
	client := daemonOf(t, home)
	rows, err := client.Sessions(t.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("sessions %v: %v", rows, err)
	}
	id := rows[0].ID
	t.Chdir(t.TempDir())
	if got := run("what came first", "--resume", id); got != "pong\n" {
		t.Fatal(got)
	}
	bodies := provider.seen()
	if len(bodies) != 2 || !strings.Contains(bodies[1], "keep this conversation") {
		t.Fatalf("did not carry history across directories (%d requests)", len(bodies))
	}
	events := eventsOf(t, run("a separate question", "--json"))
	if len(ofKind(events, "run_ended")) != 1 {
		t.Fatal("expected one streamed run")
	}
}
