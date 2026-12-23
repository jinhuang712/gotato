package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A change made with no Daemon is refused in words, where the person made it.
func TestAChangeWithNoDaemonSaysWhy(t *testing.T) {
	const why = "the Daemon did not start"
	for name, c := range map[string]struct {
		change func(a *App)
		says   func(a *App) string
		want   string
	}{
		"create a Workspace": {
			func(a *App) {
				p := a.spaces.openNew()
				p.name.Set("Site")
				a.spaces.create(p)
			},
			func(a *App) string { return a.panes.now.Peek().space.creating.problem.Peek() }, "The Daemon did not start.",
		},
		"stop a task": {
			func(a *App) { a.tasks.stop("t1") },
			func(a *App) string { return a.problem.Peek() }, "The background task could not be stopped: " + why + ".",
		},
		"rename a conversation": {
			func(a *App) {
				a.rename.start(renameTarget{id: "s1"})
				a.rename.keep("Taxes")
			},
			func(a *App) string { return a.problem.Peek() }, "The conversation could not be renamed: " + why + ".",
		},
		"delete a conversation": {
			func(a *App) { a.remove("s1") },
			func(a *App) string { return a.problem.Peek() }, "The conversation could not be deleted: " + why + ".",
		},
		"refresh the catalog": {
			func(a *App) { a.models.refreshCatalog() },
			func(a *App) string { return a.models.form.problem.Peek() }, "The catalog could not be refreshed: " + why + ".",
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, posts := noDaemonApp(t)
			c.change(a)
			(<-posts)()
			if got := c.says(a); got != c.want {
				t.Errorf("the window says %q, want %q", got, c.want)
			}
		})
	}
}

// noDaemonApp is a window with no Daemon and one conversation, and what it
// posted.
func noDaemonApp(t *testing.T) (*App, chan func()) {
	t.Helper()
	posts := make(chan func(), 16)
	a := New(Config{Post: func(f func()) { posts <- f }, Home: "/Users/sam"})
	t.Cleanup(a.Close)
	a.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task"}})
	return a, posts
}
