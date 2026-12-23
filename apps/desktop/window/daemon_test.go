package window

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
)

// An answer of the Daemon reaches the window through post alone.
func TestAnswersComeThroughPost(t *testing.T) {
	refused := errors.New("refused")
	posts := make(chan func(), 1)
	d := &daemon{backend: &fakeDaemon{}, ctx: t.Context(), post: func(fn func()) { posts <- fn }}

	var answer string
	var problem error
	answered := false
	ask(d, func(Backend, context.Context) (string, error) { return "four", nil }, func(got string, err error) {
		answer, problem, answered = got, err, true
	})
	take := <-posts
	if answered {
		t.Fatal("the answer was taken before the UI thread ran it")
	}
	take()
	if answer != "four" || problem != nil {
		t.Fatalf("ask gave %q and %v, want the answer", answer, problem)
	}

	tell(d, func(Backend, context.Context) error { return refused }, func(err error) { problem = err })
	take = <-posts
	if errors.Is(problem, refused) {
		t.Fatal("the refusal was taken before the UI thread ran it")
	}
	take()
	if !errors.Is(problem, refused) {
		t.Fatalf("tell gave %v, want the refusal", problem)
	}
}

// A call ends with what asked it, as the window or a page of it, and an answer
// that comes later is dropped.
func TestAnAnswerAfterTheEndIsDropped(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	posts := make(chan func(), 1)
	d := (&daemon{backend: &fakeDaemon{}, ctx: t.Context(), post: func(fn func()) { posts <- fn }}).within(ctx)
	ended := false
	fetch(d, func(_ Backend, ctx context.Context) (string, error) {
		<-ctx.Done()
		return "late", nil
	}, func(string, error) { ended = true })
	stop()
	(<-posts)()
	if ended {
		t.Error("the answer was taken after what asked was gone")
	}
}

// The window opens also when the Daemon did not start. Every page of Settings
// and every pane then opens with nothing behind it, and a change is refused with
// the reason.
func TestPanesOpenWithNoDaemon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		posts := make(chan func(), 1)
		a := New(Config{Post: func(fn func()) { posts <- fn }, Home: "/home/sam", Problem: "The Daemon did not start."})
		a.Start()
		r := &cardRig{t, a, ui.NewTester(a.View, snapWidth, snapHeight)}
		r.saysAll("The Daemon did not start.")
		a.ToggleSettings()
		for i := range settingsPages {
			page := settingsPage(i)
			a.panes.showPage(page)
			settle(r.tt)
			if page == pageRules {
				r.click("Suggest rules")
				(<-posts)()
				r.saysAll("The change could not be saved: the Daemon did not start.")
			}
		}
		a.ToggleSettings()
		a.OpenSearch()
		settle(r.tt)
		r.tt.Type("a word")
		a.spaces.openNew()
		settle(r.tt)
		a.startNewIn("/home/sam/shop")
		settle(r.tt)
		synctest.Wait()
		if len(posts) > 0 {
			t.Error("the window asked a Daemon it does not have")
		}
		a.Close()
	})
}
