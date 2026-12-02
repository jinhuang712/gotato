package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// cutOutput runs a command as session whose output the tool cuts, and returns
// the file the result names for the whole of it.
func cutOutput(t *testing.T, s *Sandbox, session models.SessionID) string {
	t.Helper()
	r, err := callWith(t, s, toolCall{session: session, id: contract.ToolBash, args: contract.BashArgs{Command: "seq 1 3000"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	first, _, _ := strings.Cut(textOf(r), "\n")
	if !strings.HasPrefix(first, "[Output cut:") {
		t.Fatalf("the output was not cut: %q", first)
	}
	return strings.TrimSuffix(first[strings.Index(first, "/"):], "]")
}

// background starts a background task as session and returns its log.
func background(t *testing.T, s *Sandbox, session models.SessionID) string {
	t.Helper()
	r, err := callWith(t, s, toolCall{session: session, id: contract.ToolBash, args: contract.BashArgs{Command: "sleep 60", Background: true}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	return r.Metadata[contract.MetaLog]
}

// The whole of a cut output and the log of a background task are kept in the
// Scratchpad of the Session whose call made them, and nowhere else.
func TestACallKeepsItsFilesInItsSessionsScratchpad(t *testing.T) {
	s, _ := newTestSandbox(t)
	whole, log := cutOutput(t, s, "a"), background(t, s, "b")
	if got, want := filepath.Dir(whole), filepath.Join(s.cfg.ScratchDir, "a"); got != want {
		t.Errorf("the whole output is in %s, want %s", got, want)
	}
	if got := strings.Count(readFile(t, whole), "\n"); got != 3000 {
		t.Errorf("the whole output holds %d lines, want 3000", got)
	}
	if got, want := filepath.Dir(log), filepath.Join(s.cfg.ScratchDir, "b"); got != want {
		t.Errorf("the task's log is in %s, want %s", got, want)
	}
	entries, err := os.ReadDir(s.cfg.ScratchDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("the scratch directory holds %d entries, want the folders of 2 Sessions", len(entries))
	}
}

// Forget stops the tasks of one Session and removes its Scratchpad, and
// leaves another Session's task running with its files.
func TestForgetRemovesOneSessionsScratchpadAndStopsItsTasks(t *testing.T) {
	s, _ := newTestSandbox(t)
	gone := []string{cutOutput(t, s, "a"), background(t, s, "a")}
	kept := []string{cutOutput(t, s, "b"), background(t, s, "b")}
	if err := s.Forget("a"); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.cfg.ScratchDir, "a")); !os.IsNotExist(err) {
		t.Errorf("the Scratchpad of the forgotten Session is still there: %v, files %v", err, gone)
	}
	for _, file := range kept {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("a file of the other Session is gone: %v", err)
		}
	}
	tasks := s.Tasks()
	if len(tasks) != 1 || tasks[0].Session != "b" || !tasks[0].Running {
		t.Errorf("tasks after Forget = %+v, want the running task of the other Session alone", tasks)
	}
	if err := s.Forget("nobody"); err != nil {
		t.Errorf("Forget of a Session that kept nothing: %v", err)
	}
}

// A Session ID that is not one name gets no Scratchpad, so nothing is written
// or removed outside the scratch directory.
func TestAScratchpadTakesOnlyAnIDThatIsOneName(t *testing.T) {
	s, _ := newTestSandbox(t)
	outside := filepath.Join(filepath.Dir(s.cfg.ScratchDir), "outside")
	writeFile(t, filepath.Join(outside, "keep.txt"), "kept")
	for _, id := range []models.SessionID{"../outside", "a/b", "..", "."} {
		r, err := callWith(t, s, toolCall{session: id, id: contract.ToolBash, args: contract.BashArgs{Command: "sleep 60", Background: true}})
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, r, models.ToolResultStatusFailed)
		if err := s.Forget(id); err == nil {
			t.Errorf("Forget(%q) succeeded", id)
		}
	}
	if got := readFile(t, filepath.Join(outside, "keep.txt")); got != "kept" {
		t.Errorf("the file outside the scratch directory reads %q", got)
	}
	if n := len(s.Tasks()); n != 0 {
		t.Errorf("%d tasks started", n)
	}
}
