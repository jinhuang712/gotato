package window

import (
	"context"
	"errors"
	"testing"
)

// An answer of the Daemon reaches the window through post alone, and a call
// ends with the window.
func TestAnswersComeThroughPost(t *testing.T) {
	refused := errors.New("refused")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	posts := make(chan func(), 1)
	d := daemon{ctx: ctx, post: func(fn func()) { posts <- fn }}

	var answer string
	var problem error
	answered := false
	ask(d, func(ctx context.Context) (string, error) { return "four", ctx.Err() }, func(got string, err error) {
		answer, problem, answered = got, err, true
	})
	take := <-posts
	if answered {
		t.Fatal("the answer was taken before the UI thread ran it")
	}
	take()
	if answer != "four" || !errors.Is(problem, context.Canceled) {
		t.Fatalf("ask gave %q and %v, want the answer and the window's end", answer, problem)
	}

	tell(d, func(context.Context) error { return refused }, func(err error) { problem = err })
	take = <-posts
	if errors.Is(problem, refused) {
		t.Fatal("the refusal was taken before the UI thread ran it")
	}
	take()
	if !errors.Is(problem, refused) {
		t.Fatalf("tell gave %v, want the refusal", problem)
	}
}
