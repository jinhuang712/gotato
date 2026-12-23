package window

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The catalog of the folder picked last stands, whichever the Daemon answers
// last.
func TestAnOldCatalogOverwritesNoNewerOne(t *testing.T) {
	r := newRig(t)
	r.daemon.spaces.set(func(f *fakeSpaces) {
		f.skills = map[string][]contract.SkillInfo{"/one": {{Name: "one"}}, "/two": {{Name: "two"}}}
	})
	gate, asked, answered := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.daemon.catalogGate = func(dir string) {
		if dir == "/one" {
			close(asked)
			<-gate
			// The answer is posted once this returns.
			time.AfterFunc(20*time.Millisecond, func() { close(answered) })
		}
	}
	skill := func() string {
		if skills := r.app.catalog.Peek().Skills; len(skills) > 0 {
			return skills[0].Name
		}
		return ""
	}
	r.app.workspace.Set("/one")
	r.app.reload()
	<-asked
	r.app.workspace.Set("/two")
	r.app.reload()
	r.until("the catalog of the second folder", func() bool { return skill() == "two" })
	close(gate)
	<-answered
	r.until("the late answer is taken", func() bool { return len(r.posts) == 0 })
	if skill() != "two" {
		t.Errorf("the window offers the skills of %q", skill())
	}
}
