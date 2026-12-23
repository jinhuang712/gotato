package window

import "testing"

// lateRig is an App whose lists the test asks for and whose answers it takes
// when it wants, so that an answer can come late.
type lateRig struct {
	t      *testing.T
	app    *App
	daemon *fakeDaemon
	posts  chan func()
}

func newLateRig(t *testing.T, d *fakeDaemon) *lateRig {
	t.Helper()
	posts := make(chan func(), 16)
	a := New(Config{Backend: d, Post: func(f func()) { posts <- f }, Home: "/Users/sam"})
	t.Cleanup(a.Close)
	return &lateRig{t: t, app: a, daemon: d, posts: posts}
}

// take runs the answers that arrive until done reports true.
func (r *lateRig) take(done func() bool) {
	r.t.Helper()
	for !done() {
		(<-r.posts)()
	}
}
