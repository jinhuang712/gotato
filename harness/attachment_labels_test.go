package harness

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// notes writes a file of each name to a folder, and returns their paths.
func notes(t *testing.T, names ...string) []string {
	t.Helper()
	dir := t.TempDir()
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, name)
		if err := os.WriteFile(paths[i], []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

// asFile hands over the file at path under a label.
func asFile(label, path string) []contract.Attachment {
	return []contract.Attachment{{Label: label, Path: path}}
}

// Each Client numbers the files by what it happens to see. A label that the
// conversation gave another file gets the next number, in the text too, and a
// file that is handed over again keeps the label it had.
func TestTheDaemonNumbersTheFiles(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(testkit.Text("one"), testkit.Text("two"), testkit.Text("three"), testkit.Text("four"))
	r := newRig(t, model, keepsFiles)
	s := r.create(t.TempDir())
	at := notes(t, "a.txt", "b.txt")
	runs := 0
	for _, c := range []struct{ said, label, path, want string }{
		{"see [File #1]", "File #1", at[0], "File #1"},
		{"and [File #1]", "File #1", at[1], "File #2"},
		{"again [File #1]", "File #1", at[0], "File #1"},
		{"again [File #1]", "File #1", at[1], "File #2"},
	} {
		runs++
		r.completes(s.ID, contract.Prompt{Text: c.said, Attachments: asFile(c.label, c.path)}, runs)
		text, files := lastSent(t, model)
		if want := contract.RenameMarks(c.said, map[string]string{c.label: c.want}); text != want || len(files) != 1 || files[0].Label != c.want || files[0].Path != c.path {
			t.Errorf("%q with %s reached the model as %q with %+v, want %q", c.said, c.path, text, files, want)
		}
	}
}

// Files that wait in the queue have their numbers too, and the answer says the
// text as the model will read it.
func TestTheDaemonNumbersTheFilesOfTheQueue(t *testing.T) {
	t.Parallel()
	model, release := blocked(testkit.Text("one"), testkit.Text("two"), testkit.Text("three"))
	defer release()
	r := newRig(t, model, keepsFiles)
	s := r.create(t.TempDir())
	at := notes(t, "a.txt", "b.txt", "c.txt")
	if status, code := r.prompt(s.ID, contract.Prompt{Text: "[File #1]", Attachments: asFile("File #1", at[0])}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d %s", status, code)
	}
	for i, want := range []string{"File #2", "File #3"} {
		var sent contract.Sent
		m := contract.Message{Kind: contract.MessageFollowUp, Text: "and [File #1]", Attachments: asFile("File #1", at[i+1])}
		if status := r.do(http.MethodPost, path(contract.RouteMessages, s.ID), m, &sent); status != http.StatusAccepted || !sent.Queued {
			t.Fatalf("message = %d, %+v", status, sent)
		}
		text, files := contract.SplitAttachments(sent.Text)
		if text != "and ["+want+"]" || len(files) != 1 || files[0].Label != want || files[0].Path != at[i+1] {
			t.Errorf("the Client was told %q with %+v, want the label %s", text, files, want)
		}
	}
	release()
	testkit.Eventually(t, "the Run to end", func() bool { return r.runsEnded(s.ID, core.RunStatusCompleted) == 1 })
}

// A refused message takes no label from another one that carries the same file
// and waits.
func TestARefusedMessageTakesNoLabelFromAnother(t *testing.T) {
	t.Parallel()
	l := newFileLabels()
	both, one := []contract.Attachment{{Label: "File #1", Path: "/a"}, {Label: "File #2", Path: "/b"}}, asFile("File #1", "/a")
	l.add("s", one)
	l.add("s", both)
	l.drop("s", both)
	if got := l.of("s"); len(got) != 1 || got[0].Label != "File #1" || got[0].Path != "/a" {
		t.Errorf("held = %+v, want the file of the message that waits", got)
	}
	l.drop("s", one)
	if got := l.of("s"); len(got) != 0 || len(l.given) != 0 {
		t.Errorf("held = %+v, want nothing", got)
	}
}

// A refused message leaves its numbers to the next one, whether it was a prompt
// or a message that found no Run.
func TestARefusedMessageGivesItsNumbersBack(t *testing.T) {
	t.Parallel()
	for name, send := range map[string]func(r *rig, id string, files []contract.Attachment) int{
		"a prompt": func(r *rig, id string, files []contract.Attachment) int {
			status, _ := r.prompt(id, contract.Prompt{Text: "see [File #1]", Attachments: files})
			return status
		},
		"a message": func(r *rig, id string, files []contract.Attachment) int {
			m := contract.Message{Kind: contract.MessageFollowUp, Text: "see [File #1]", Attachments: files}
			return r.do(http.MethodPost, path(contract.RouteMessages, id), m, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := testkit.NewFakeModel(testkit.Text("one"))
			var refuse atomic.Bool
			refuse.Store(true)
			r := newRig(t, model, func(cfg *testConfig) {
				keepsFiles(cfg)
				cfg.Registry = pinsWith(func(models.SessionID, string) (func(), error) {
					if refuse.Load() {
						return nil, errors.New("no rules")
					}
					return func() {}, nil
				})
			})
			id := r.create(t.TempDir()).ID
			at := notes(t, "a.txt", "b.txt")
			if status := send(r, id, asFile("File #1", at[0])); status/100 == 2 {
				t.Fatalf("the first = %d, want it refused", status)
			}
			refuse.Store(false)
			if status := send(r, id, asFile("File #1", at[1])); status != http.StatusAccepted {
				t.Fatalf("the second = %d", status)
			}
			testkit.Eventually(t, "the Run to end", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == 1 })
			if text, files := lastSent(t, model); text != "see [File #1]" || len(files) != 1 || files[0].Label != "File #1" || files[0].Path != at[1] {
				t.Errorf("the model was sent %q with %+v, want the first number", text, files)
			}
		})
	}
}
