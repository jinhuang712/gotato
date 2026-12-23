package window

import (
	"os"
	"path/filepath"
	"testing"
)

// What is opened runs when it is a script or an app, so each rule of what the
// window opens lets only its own kind of file through.
func TestWhatTheWindowOpens(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var opened, shown string
	o := &opener{open: func(path string) { opened = path }, reveal: func(path string) { shown = path }, thumbs: &thumbs{}}
	for _, c := range []struct {
		name            string
		rule, log, file bool
	}{
		{name: "rule.md", rule: true},
		{name: "task.log", log: true},
		{name: "shot.png", file: true},
		{name: "run.sh"},
		{name: "run.command"},
		{name: "shot.png.app"},
		{name: "main.go"},
	} {
		path := at(c.name)
		if o.opensRule(path) != c.rule || o.opensLog(path) != c.log {
			t.Errorf("%s: opened as a rule %v, as a log %v", c.name, o.opensRule(path), o.opensLog(path))
		}
		opened, shown = "", ""
		o.openFile(path)
		if (opened == path) != c.file || (shown == path) == c.file {
			t.Errorf("%s: opened %q, shown %q", c.name, opened, shown)
		}
	}
	opened, shown = "", ""
	if o.openFile(""); opened != "" || shown != "" {
		t.Errorf("no path: opened %q, shown %q", opened, shown)
	}
	none := &opener{thumbs: &thumbs{}}
	none.openFile(at("other.png"))
	if none.opensRule(at("other.md")) || none.opensLog(at("other.log")) || none.fileActions(at("one")) != nil {
		t.Error("a window with no way to open a path offers one")
	}
}
