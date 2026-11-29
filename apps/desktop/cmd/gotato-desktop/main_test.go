package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/client"
	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// firstRunWait is how long the test waits for the Daemon to end.
const firstRunWait = 10 * time.Second

// On a machine that never ran Gotato Desktop, with no key set, the window's
// first step starts the real program as a Daemon, and the Daemon serves:
// it lists, it makes a conversation, it refuses a prompt for the missing
// key, and it ends when asked.
func TestAFirstRunStartsTheDaemon(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gotato-desktop")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build the program: %v\n%s", err, out)
	}
	// A socket's path has a small limit, so the home directory is short.
	home, err := os.MkdirTemp("", "gh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("ANTHROPIC_API_KEY", "")

	ctx := context.Background()
	daemon, err := connect(home, bin)
	if err != nil {
		t.Fatalf("connect on a first run: %v", err)
	}
	t.Cleanup(func() { _ = daemon.Shutdown(ctx) })
	status, err := daemon.Status(ctx)
	if err != nil || status.PID == os.Getpid() || status.DataDir != filepath.Join(home, ".gotato") {
		t.Fatalf("the Daemon's status is %+v (%v)", status, err)
	}
	catalog, err := daemon.Catalog(ctx, home)
	if err != nil || catalog.KeySet || len(catalog.Models) == 0 {
		t.Fatalf("the catalog is %+v (%v)", catalog, err)
	}
	session, err := daemon.NewSession(ctx, contract.NewSession{Workspace: home})
	if err != nil {
		t.Fatalf("a new conversation: %v", err)
	}
	err = daemon.Prompt(ctx, session.ID, contract.Prompt{Text: "hello"})
	if !client.IsCode(err, contract.CodeNoKey) {
		t.Fatalf("a prompt with no key: %v, want the code %s", err, contract.CodeNoKey)
	}
	if err := daemon.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	deadline := time.Now().Add(firstRunWait)
	for daemon.Healthy(ctx) {
		if time.Now().After(deadline) {
			t.Fatal("the Daemon still answers after a shutdown")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
