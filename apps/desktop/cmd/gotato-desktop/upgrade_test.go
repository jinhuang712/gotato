//go:build unix

package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// besideARun starts a Daemon with a Run whose command waits for the file
// release, as an upgrade or the headless command leaves one, and then opens
// the window on a Daemon of its own with that conversation selected.
func besideARun(t *testing.T) (older, newer *client.Client, v *redialView, provider *crashProvider, release string) {
	t.Helper()
	bin := buildProgram(t)
	provider = &crashProvider{}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	home, workspace := crashHome(t, server.URL)
	pidFile := filepath.Join(home, "shell.pid")
	release = filepath.Join(home, "release")
	provider.command = "echo $$ > " + pidFile + "; until [ -e " + release + " ]; do sleep 0.1; done"
	ctx := context.Background()

	dirs := local.DirsOf(home)
	socket, err := client.Start(ctx, bin, dirs.Run, filepath.Join(dirs.Logs, logFile))
	if err != nil {
		t.Fatalf("start the older Daemon: %v", err)
	}
	older = client.New(client.Config{Socket: socket})
	// [LIVENESS] both Daemons end with the test.
	t.Cleanup(func() { _ = older.Shutdown(ctx) })
	session, err := older.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := older.Prompt(ctx, session.ID, contract.Prompt{Text: "run the long command"}); err != nil {
		t.Fatal(err)
	}
	shellOf(t, pidFile)

	newer, err = connectWindow(home, bin)
	if err != nil {
		t.Fatalf("start the window's Daemon: %v", err)
	}
	t.Cleanup(func() { _ = newer.Shutdown(ctx) })
	v = &redialView{t: t, posts: make(chan func(), 1024)}
	v.app = window.New(window.Config{
		Backend: window.NewRemote(newer), Post: func(fn func()) { v.posts <- fn }, Home: home, Workspace: workspace,
	})
	t.Cleanup(v.app.Close)
	v.tt = ui.NewTester(v.app.View, redialWidth, redialHeight)
	v.app.Start()
	v.pump("the conversation in the list", crashWait, func() bool { return v.shows("run the long command") })
	if err := v.tt.Click("run the long command"); err != nil {
		t.Fatal(err)
	}
	v.pump("the Run of the older Daemon", crashWait, func() bool { return v.shows("until [ -e") && v.shows("Running") })
	return older, newer, v, provider, release
}

// After an upgrade the new window shows the Run the old Daemon still works
// on, and the old Daemon finishes it. Nothing then holds the old Daemon, and
// the next message runs in the new one.
func TestAnUpgradeLeavesTheRunToTheOldDaemon(t *testing.T) {
	older, newer, v, provider, release := besideARun(t)
	ctx := context.Background()
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	v.pump("the reply of the old Daemon", crashWait, func() bool { return v.shows("pong") && !v.shows("Running") })
	if v.shows("interrupted") || v.shows("Reconnecting") {
		t.Errorf("the window shows a broken Run: %q", v.tt.Texts())
	}
	waitFor(t, "nothing to hold the old Daemon", func() bool {
		status, err := older.Status(ctx)
		return err == nil && status.Leases == contract.Leases{}
	})

	v.tt.Type("and now?")
	v.tt.Key(0, ui.KeyEnter)
	v.pump("the next reply", crashWait, func() bool { return len(provider.requests()) == 3 && !v.shows("Running") })
	if status, err := older.Status(ctx); err != nil || len(status.Running) > 0 || status.Leases.Runs > 0 {
		t.Errorf("the old Daemon took the next message: %+v, %v", status, err)
	}
	if status, err := newer.Status(ctx); err != nil || status.Leases.Clients != 1 {
		t.Errorf("the window's Daemon: %+v, %v, want the window as its Client", status, err)
	}
}

// When the Daemon that runs a conversation is killed, the Daemon beside it
// ends the Run as interrupted, though it has been up all along.
func TestTheDaemonBesideSettlesAKilledOne(t *testing.T) {
	older, _, v, _, _ := besideARun(t)
	killDaemon(t, older)
	v.pump("the call to show as interrupted", redialRecover, func() bool {
		return v.shows("interrupted") && !v.shows("Reconnecting") && !v.shows("Running")
	})
}
