//go:build unix

package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/window"
	"github.com/jinhuang712/gotato/harness/contract"
)

// A Run already started by another Client shows through its reply without
// the window creating a second Session or prompting.
func TestOpenSessionDuringARun(t *testing.T) {
	bin := buildProgram(t)
	release := make(chan struct{}, 1)
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		<-release
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(provider.Close)
	defer close(release)
	home, workspace := crashHome(t, provider.URL)
	c, err := connectWindow(home, bin)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Cleanup(func() { _ = c.Shutdown(ctx) })
	s, err := c.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prompt(ctx, s.ID, contract.Prompt{Text: "hello from the terminal"}); err != nil {
		t.Fatal(err)
	}

	v := &redialView{t: t, posts: make(chan func(), 1024)}
	v.app = window.New(window.Config{
		Backend: window.NewRemote(c), Post: func(fn func()) { v.posts <- fn }, Home: home,
	})
	t.Cleanup(v.app.Close)
	v.tt = ui.NewTester(v.app.View, redialWidth, redialHeight)
	v.app.Start()
	v.app.OpenSession(requestedSession([]string{"--open-session", s.ID}))
	v.app.ToggleSidebar()
	v.pump("the live prompt", crashWait, func() bool { return v.shows("hello from the terminal") && v.shows("Stop") })
	release <- struct{}{}
	v.pump("the reply", crashWait, func() bool { return v.shows("pong") })
	list, err := c.Sessions(ctx)
	if err != nil || len(list) != 1 || list[0].ID != s.ID || requests.Load() != 1 {
		t.Fatalf("got Sessions %+v (%v) and %d requests", list, err, requests.Load())
	}
}
