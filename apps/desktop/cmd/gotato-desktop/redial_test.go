//go:build unix

package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// The offscreen window's size, and how far its clock moves while nothing
// arrives.
const (
	redialWidth  = 1180
	redialHeight = 780
	redialIdle   = 20 * time.Millisecond
	redialTick   = time.Second
)

// redialView is the window drawn offscreen, with the queue its goroutines
// post to in place of a window's thread.
type redialView struct {
	t     *testing.T
	app   *window.App
	tt    *ui.Tester
	posts chan func()
}

// openRedialView starts a window that works through c's Daemon.
func openRedialView(t *testing.T, c *client.Client, home, workspace string) *redialView {
	t.Helper()
	v := &redialView{t: t, posts: make(chan func(), 1024)}
	v.app = window.New(window.Config{
		Backend: window.NewRemote(c), Post: func(fn func()) { v.posts <- fn }, Home: home, Workspace: workspace,
	})
	t.Cleanup(v.app.Close)
	v.tt = ui.NewTester(v.app.View, redialWidth, redialHeight)
	v.app.Start()
	return v
}

// shows reports whether any text on screen holds want.
func (v *redialView) shows(want string) bool {
	return strings.Contains(strings.Join(v.tt.Texts(), "\n"), want)
}

// pump runs what the window posts, as its thread would, and moves its clock
// while nothing arrives, until done holds or testkit.HangLimit passes.
func (v *redialView) pump(what string, done func() bool) {
	v.t.Helper()
	timeout := time.After(testkit.HangLimit)
	for !done() {
		select {
		case fn := <-v.posts:
			fn()
			v.tt.Frame()
		case <-time.After(redialIdle):
			v.tt.Advance(redialTick)
		case <-timeout:
			v.t.Fatalf("waited %s for %s; the window shows %q", testkit.HangLimit, what, v.tt.Texts())
		}
	}
}

// dead reports whether no process has the pid.
func dead(pid int) bool { return syscall.Kill(pid, 0) != nil }

// The window's Daemon is killed while bash runs. The window starts a new
// Daemon on the same home by itself, shows the call as interrupted once the
// new Daemon settled the Session, drops the "Reconnecting" line, and a new
// message starts a Run there.
func TestTheWindowBringsADaemonBackAfterAKill(t *testing.T) {
	bin := buildProgram(t)
	provider := &crashProvider{}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	home, workspace := crashHome(t, server.URL)
	pidFile := filepath.Join(home, "shell.pid")
	provider.command = "echo $$ > " + pidFile + "; sleep 60"
	ctx := context.Background()

	c, err := connectWindow(home, bin)
	if err != nil {
		t.Fatalf("start the Daemon: %v", err)
	}
	// [LIVENESS] the Daemon the window started last ends with the test.
	t.Cleanup(func() { _ = c.Shutdown(ctx) })
	first, err := c.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// [LIVENESS] the first Daemon ends with the test, should the kill not come.
	t.Cleanup(func() { _ = syscall.Kill(first.PID, syscall.SIGKILL) })
	v := openRedialView(t, c, home, workspace)
	v.pump("the catalog", func() bool { return v.shows("Haiku 5.5") })
	v.tt.Type("run the long command")
	v.tt.Key(0, ui.KeyEnter)
	v.pump("bash to run", func() bool { return v.shows("sleep 60") && v.shows("Running") })
	shellOf(t, pidFile)

	if err := syscall.Kill(first.PID, syscall.SIGKILL); err != nil {
		t.Fatalf("kill the Daemon: %v", err)
	}
	killed := time.Now()
	testkit.Eventually(t, "the killed Daemon to end", func() bool { return dead(first.PID) })
	v.pump("the call to show as interrupted", func() bool {
		return v.shows("interrupted") && !v.shows("Reconnecting") && !v.shows("Running")
	})
	t.Logf("the window recovered %s after the kill", time.Since(killed).Round(time.Millisecond))
	second, err := c.Status(ctx)
	if err != nil || second.PID == first.PID || dead(second.PID) || second.DataDir != filepath.Join(home, ".gotato") {
		t.Fatalf("after the kill the window reaches %+v (%v), want a new Daemon on the home", second, err)
	}
	if v.shows("Running") {
		t.Fatalf("the window still shows a Run in flight: %q", v.tt.Texts())
	}

	v.tt.Type("what happened?")
	v.tt.Key(0, ui.KeyEnter)
	v.pump("the new Daemon to run the message", func() bool {
		return len(provider.requests()) == 2 && v.shows("pong")
	})
	if now, err := c.Status(ctx); err != nil || now.PID != second.PID {
		t.Fatalf("the message went to %+v (%v), want the new Daemon %d", now, err, second.PID)
	}
	checkNextRequest(t, provider.requests())
}
