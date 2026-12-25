package window

import (
	"testing"
	"testing/synctest"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A list of tasks that was asked for before a task was stopped does not bring
// the task back, however late it comes.
func TestAnOldListBringsNoStoppedTaskBack(t *testing.T) {
	r := newLateRig(t, &fakeDaemon{tasks: []contract.TaskInfo{{ID: "t1", Session: "s1", Running: true}}})
	r.app.tasks.reload()
	old := <-r.posts
	r.daemon.count(func() int { r.daemon.tasks = nil; return 0 })
	r.app.tasks.stop("t1")
	r.take(func() bool { return r.app.tasks.Peek() != nil })
	old()
	if left := r.app.tasks.Peek(); len(left) != 0 {
		t.Errorf("the window lists %+v after the stop", left)
	}
}

// Nor does a list of conversations bring back the title or the folder that a
// conversation had before the person changed it.
func TestAnOldListBringsNoTitleOrFolderBack(t *testing.T) {
	before := contract.SessionInfo{ID: "s1", Title: "A task", Workspace: "/one"}
	for name, c := range map[string]struct {
		change func(a *App)
		sent   func(d *fakeDaemon) int
		want   contract.SessionInfo
	}{
		"title": {
			func(a *App) { a.convs.rename("s1", "Taxes", func(error) {}) },
			func(d *fakeDaemon) int { return d.count(func() int { return len(d.renamed) }) },
			contract.SessionInfo{ID: "s1", Title: "Taxes", Workspace: "/one"},
		},
		"folder": {
			func(a *App) { a.spaces.workIn(newConversation("s1", func() {}), "/two") },
			func(d *fakeDaemon) int { return len(d.moves.list()) },
			contract.SessionInfo{ID: "s1", Title: "A task", Workspace: "/two"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLateRig(t, &fakeDaemon{listed: []contract.SessionInfo{before}})
			r.app.convs.sessions.reload()
			r.take(func() bool { return r.app.convs.sessions.Peek() != nil })
			r.app.convs.sessions.reload()
			old := <-r.posts
			c.change(r.app)
			for c.sent(r.daemon) == 0 {
				continue
			}
			old()
			if got, _ := r.app.convs.session("s1"); got.Title != c.want.Title || got.Workspace != c.want.Workspace {
				t.Errorf("the list says %q in %q, want %q in %q", got.Title, got.Workspace, c.want.Title, c.want.Workspace)
			}
		})
	}
}

// Nor does a list of skills bring back one that a Workspace had before.
func TestAnOldListBringsNoSkillBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newLateRig(t, &fakeDaemon{})
		has := func(skill string) {
			r.daemon.spaces.set(func(f *fakeSpaces) {
				f.skills = map[string][]contract.SkillInfo{taxesDir: {{Name: skill}}}
			})
		}
		r.app.spaces.list.hear(contract.WorkspaceList{Workspaces: []contract.WorkspaceInfo{taxesSpace()}})
		p := r.app.spaces.newPage("taxes")
		has("old")
		r.app.spaces.loadSkills(p)
		synctest.Wait()
		has("new")
		r.app.spaces.loadSkills(p)
		r.takeLastFirst()
		if got := p.skills.Peek(); len(got) != 1 || got[0].Name != "new" {
			t.Errorf("the view lists %+v", got)
		}
	})
}
