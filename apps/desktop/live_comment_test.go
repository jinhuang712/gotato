package desktop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/local"
)

// The model that a comment is tried on, and the variable of its key.
const (
	liveCommentModel = "opencode-go/deepseek-v4.1-flash"
	liveCommentKey   = "OPENCODE_API_KEY"
)

// greeting is the file of the task, whose third line the person comments on.
const greeting = "package greet\n\nfunc Greet(name string) string {\n\treturn \"Hello, \" + name\n}\n\nfunc Leave(name string) string {\n\treturn \"Bye, \" + name\n}\n"

// A person has a real model change a file, comments on one line of the change and sends
// the comment with no other words. The model does what it says at that line and leaves
// the function that reads alike.
func TestLiveACommentOnALine(t *testing.T) {
	if os.Getenv(liveEnv) == "" {
		t.Skip("set " + liveEnv + "=1 to run against the real model")
	}
	d := newDesk(t)
	path := filepath.Join(d.workspace, "greet.go")
	if err := os.WriteFile(path, []byte(greeting), 0o600); err != nil {
		t.Fatal(err)
	}
	global := configure(t, d, liveCommentKey+"="+liveKey(t, liveCommentKey)+"\n")
	if err := os.WriteFile(filepath.Join(global, contract.ModelsFile), []byte(`{"default": {"model": "`+liveCommentModel+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, stop := serveDaemon(t, d, local.Config{DataDir: d.data, GlobalDir: global, Version: "live"})
	defer stop()
	l := &live{t: t, v: openWindow(t, c, d), c: c, dir: os.Getenv(liveDirEnv)}
	l.v.tt.SetScale(liveScale)
	l.v.until("DeepSeek")
	runs := []liveRun{l.work("In greet.go, make Greet say \"Welcome, \" in place of \"Hello, \". Change nothing else.")}

	l.v.app.ToggleOverview()
	l.v.tt.Frame()
	l.v.press("greet.go, changed")
	l.v.until("Comment on line 4", "Welcome")
	l.v.press("Comment on line 3")
	l.v.tt.Type("Rename this parameter to visitor.")
	l.v.press("Add comment")
	l.shoot("comment")
	l.v.press("1 comment \u00b7 Write to the Agent")
	l.v.tt.Advance(e2eSettle)
	l.shoot("composer")
	runs = append(runs, l.sends("a comment on line 3 of greet.go"))
	l.report(runs)

	for i, run := range runs {
		if run.Status != core.RunStatusCompleted {
			t.Errorf("run %d ended %s, want completed", i+1, run.Status)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(got); !strings.Contains(text, "Greet(visitor string)") || !strings.Contains(text, "+ visitor") || !strings.Contains(text, "Leave(name string)") {
		t.Errorf("after the comment the file reads:\n%s", text)
	}
}
