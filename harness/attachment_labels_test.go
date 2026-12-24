package harness

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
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
