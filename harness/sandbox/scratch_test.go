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
	_, saved := cutNote(t, textOf(r))
	return saved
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

// A command, in the foreground and in the background, sees its own Session's
// Scratchpad in the variable the contract names, and the folder exists when
// the command starts.
func TestACommandSeesItsSessionsScratchpadInItsEnvironment(t *testing.T) {
	s, _ := newTestSandbox(t)
	probe := `printf '%s' "$` + contract.ScratchpadEnv + `"; test -d "$` + contract.ScratchpadEnv + `" && printf ' exists'`
	for _, session := range []models.SessionID{"a", "b"} {
		want := filepath.Join(s.cfg.ScratchDir, string(session))
		r, err := callWith(t, s, toolCall{session: session, id: contract.ToolBash, args: contract.BashArgs{Command: probe}})
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, r, models.ToolResultStatusOK)
		if got := textOf(r); got != want+" exists" {
			t.Errorf("a command of %s printed %q, want %q", session, got, want+" exists")
		}
	}
	r, err := callWith(t, s, toolCall{session: "c", id: contract.ToolBash, args: contract.BashArgs{Command: probe, Background: true}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	log := r.Metadata[contract.MetaLog]
	want := filepath.Join(s.cfg.ScratchDir, "c")
	poll(t, "the background command's output", func() bool { return readFile(t, log) == want+" exists" })
}

// write and edit take a path inside the calling Session's Scratchpad, which a
// write creates when it is missing, and the result names the path by the
// variable and not by the Session's folder.
func TestWriteAndEditAcceptThePathOfTheCallersScratchpad(t *testing.T) {
	s, _ := newTestSandbox(t)
	path := filepath.Join(s.cfg.ScratchDir, "a", "notes", "draft.txt")
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: path, Content: "one\n"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantContains(t, r, "$"+contract.ScratchpadEnv+"/notes/draft.txt")
	if info, err := os.Stat(filepath.Join(s.cfg.ScratchDir, "a")); err != nil || info.Mode().Perm() != scratchMode {
		t.Errorf("the Scratchpad is %v, %v, want mode %v", info, err, os.FileMode(scratchMode))
	}
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: path, Edits: []contract.Replacement{{OldText: "one", NewText: "two"}}}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "two\n" {
		t.Errorf("the file reads %q, want %q", got, "two\n")
	}
}

// read, write and edit take the Scratchpad's variable at the start of a path,
// in both of its spellings, and nothing of that name appears in the workspace.
func TestTheFileToolsTakeTheScratchpadsVariableInAPath(t *testing.T) {
	s, ws := newTestSandbox(t)
	plain, braced := "$"+contract.ScratchpadEnv+"/n.txt", "${"+contract.ScratchpadEnv+"}/n.txt"
	calls := []toolCall{
		{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: plain, Content: "one\n"}},
		{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: braced, Edits: []contract.Replacement{{OldText: "one", NewText: "two"}}}},
		{session: "a", id: contract.ToolRead, args: contract.ReadArgs{Path: plain}},
	}
	var last models.ToolResult
	for _, c := range calls {
		r, err := callWith(t, s, c)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, r, models.ToolResultStatusOK)
		last = r
	}
	if got := textOf(last); got != "two\n" {
		t.Errorf("read returned %q, want %q", got, "two\n")
	}
	if got := readFile(t, filepath.Join(s.cfg.ScratchDir, "a", "n.txt")); got != "two\n" {
		t.Errorf("the file in the Scratchpad reads %q, want %q", got, "two\n")
	}
	entries, err := os.ReadDir(ws)
	if err != nil || len(entries) != 0 {
		t.Errorf("the workspace holds %d entries (%v), want none", len(entries), err)
	}
}

// A path in another Session's Scratchpad, or in the scratch directory itself,
// is refused by write and edit like any path outside the workspace, and
// nothing is written or changed.
func TestWriteAndEditRefuseAnotherSessionsScratchpad(t *testing.T) {
	s, ws := newTestSandbox(t)
	other := filepath.Join(s.cfg.ScratchDir, "b", "x.txt")
	writeFile(t, other, "kept\n")
	for _, path := range []string{other, filepath.Join(s.cfg.ScratchDir, "b", "new.txt"), filepath.Join(s.cfg.ScratchDir, "a")} {
		r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: path, Content: "x"}})
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, ws, "$"+contract.ScratchpadEnv)
	}
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: other, Edits: []contract.Replacement{{OldText: "kept", NewText: "lost"}}}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusFailed)
	if got := readFile(t, other); got != "kept\n" {
		t.Errorf("the other Session's file reads %q", got)
	}
	if _, err := os.Stat(filepath.Join(s.cfg.ScratchDir, "b", "new.txt")); !os.IsNotExist(err) {
		t.Errorf("a refused write left a file in the other Scratchpad: %v", err)
	}
}

// A symbolic link inside the Scratchpad that points outside the workspace and
// the Scratchpad is refused by write and edit, and the file it points to is
// not changed.
func TestWriteAndEditRefuseALinkOutOfTheScratchpad(t *testing.T) {
	s, _ := newTestSandbox(t)
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "x.txt"), "kept\n")
	pad := filepath.Join(s.cfg.ScratchDir, "a")
	if err := os.MkdirAll(pad, scratchMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(pad, "escape")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(pad, "escape", "x.txt")
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: path, Content: "lost"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusFailed)
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: path, Edits: []contract.Replacement{{OldText: "kept", NewText: "lost"}}}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusFailed)
	if got := readFile(t, filepath.Join(outside, "x.txt")); got != "kept\n" {
		t.Errorf("the file outside reads %q", got)
	}
}
