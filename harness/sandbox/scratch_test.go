package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/sessiondir"
	"github.com/jinhuang712/gotato/internal/testkit"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	testkit.Eventually(t, "the background command's output", func() bool { return readFile(t, log) == want+" exists" })
}

// TestWriteAndEditAcceptThePathOfTheCallersScratchpad checks that write creates
// the Scratchpad and all three tools tag its paths, even under the workspace.
func TestWriteAndEditAcceptThePathOfTheCallersScratchpad(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	s.cfg.ScratchDir = filepath.Join(ws, "scratch")
	s.work = workOf(s.cfg)
	s.scratch = sessiondir.New(s.cfg.ScratchDir)
	path := filepath.Join(s.cfg.ScratchDir, "a", "notes", "draft.txt")
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: path, Content: "one\n"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantPathMetadata(t, r, path, "true")
	wantContains(t, r, "$"+contract.ScratchpadEnv+"/notes/draft.txt")
	if info, err := os.Stat(filepath.Join(s.cfg.ScratchDir, "a")); err != nil || info.Mode().Perm() != scratchMode {
		t.Errorf("the Scratchpad is %v, %v, want mode %v", info, err, os.FileMode(scratchMode))
	}
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: path, OldText: "one", NewText: "two"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantPathMetadata(t, r, path, "true")
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolRead, args: contract.ReadArgs{Path: path}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantPathMetadata(t, r, path, "true")
	if got := readFile(t, path); got != "two\n" {
		t.Errorf("the file reads %q, want %q", got, "two\n")
	}
}

// TestTheFileToolsTakeTheScratchpadsVariableInAPath checks both spellings
// of the Scratchpad variable and verifies that the workspace stays empty.
func TestTheFileToolsTakeTheScratchpadsVariableInAPath(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	plain, braced := "$"+contract.ScratchpadEnv+"/n.txt", "${"+contract.ScratchpadEnv+"}/n.txt"
	calls := []toolCall{
		{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: plain, Content: "one\n"}},
		{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: braced, OldText: "one", NewText: "two"}},
		{session: "a", id: contract.ToolRead, args: contract.ReadArgs{Path: plain}},
	}
	path := filepath.Join(s.cfg.ScratchDir, "a", "n.txt")
	var last models.ToolResult
	for _, c := range calls {
		r, err := callWith(t, s, c)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, r, models.ToolResultStatusOK)
		wantPathMetadata(t, r, path, "true")
		last = r
	}
	if got := textOf(last); got != "two\n" {
		t.Errorf("read returned %q, want %q", got, "two\n")
	}
	if got := readFile(t, path); got != "two\n" {
		t.Errorf("the file in the Scratchpad reads %q, want %q", got, "two\n")
	}
	entries, err := os.ReadDir(ws)
	if err != nil || len(entries) != 0 {
		t.Errorf("the workspace holds %d entries (%v), want none", len(entries), err)
	}
}

// TestWriteAndEditReachAnotherSessionsScratchpad checks that the tools name
// another Session's paths by their absolute paths, and that such a file is of
// nobody's work either.
func TestWriteAndEditReachAnotherSessionsScratchpad(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	other := filepath.Join(s.cfg.ScratchDir, "b", "x.txt")
	writeFile(t, other, "kept\n")
	fresh := filepath.Join(s.cfg.ScratchDir, "b", "new.txt")
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: fresh, Content: "x\n"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantPathMetadata(t, r, fresh, "true")
	wantContains(t, r, "Wrote "+fresh)
	if got := readFile(t, fresh); got != "x\n" {
		t.Errorf("the new file reads %q", got)
	}
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: other, OldText: "kept", NewText: "changed"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantPathMetadata(t, r, other, "true")
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolRead, args: contract.ReadArgs{Path: other}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	wantPathMetadata(t, r, other, "true")
	if got := readFile(t, other); got != "changed\n" {
		t.Errorf("the other Session's file reads %q", got)
	}
}

// TestWorkspaceFileToolsLeaveScratchpadMetadataUnset checks workspace paths.
func TestWorkspaceFileToolsLeaveScratchpadMetadataUnset(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	const name = "draft.txt"
	for _, c := range []toolCall{
		{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: name, Content: "one"}},
		{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: name, OldText: "one", NewText: "two"}},
		{session: "a", id: contract.ToolRead, args: contract.ReadArgs{Path: name}},
	} {
		r, err := callWith(t, s, c)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, r, models.ToolResultStatusOK)
		wantPathMetadata(t, r, filepath.Join(ws, name), "")
	}
}

func wantPathMetadata(t *testing.T, r models.ToolResult, path, scratch string) {
	t.Helper()
	if got := r.Metadata[contract.MetaPath]; got != path {
		t.Errorf("path metadata = %q, want %q", got, path)
	}
	if got := r.Metadata[contract.MetaScratchpad]; got != scratch {
		t.Errorf("Scratchpad metadata for %s = %q, want %q", path, got, scratch)
	}
}

// A symbolic link inside the Scratchpad that points elsewhere is written and
// edited through.
func TestWriteAndEditFollowALinkOutOfTheScratchpad(t *testing.T) {
	t.Parallel()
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
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolEdit, args: contract.EditArgs{Path: path, OldText: "kept", NewText: "edited"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	r, err = callWith(t, s, toolCall{session: "a", id: contract.ToolWrite, args: contract.WriteArgs{Path: filepath.Join(pad, "escape", "y.txt"), Content: "new\n"}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, filepath.Join(outside, "x.txt")); got != "edited\n" {
		t.Errorf("x.txt reads %q", got)
	}
	if got := readFile(t, filepath.Join(outside, "y.txt")); got != "new\n" {
		t.Errorf("y.txt reads %q", got)
	}
}

// Printing a saved cut output whole reuses its saved file instead of keeping a
// second copy in the Scratchpad.
func TestPrintingASavedOutputWholeSavesNoSecondCopy(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	first := cutOutput(t, s, "a")
	r, err := callWith(t, s, toolCall{session: "a", id: contract.ToolBash, args: contract.BashArgs{Command: "cat " + first}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, models.ToolResultStatusOK)
	_, second := cutNote(t, textOf(r))
	if second != first {
		t.Fatalf("cat saved a second copy %q, want %q", second, first)
	}
	entries, err := os.ReadDir(filepath.Join(s.cfg.ScratchDir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("Scratchpad holds %d files, want 1", len(entries))
	}
}

// Sweep removes orphan Scratchpads of deleted Sessions and stale Scratchpads
// untouched past maxAge, while keeping fresh Sessions, active Runs, and
// Sessions with running background tasks.
func TestSweepRemovesOrphanAndStaleScratchpads(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	old := now.Add(-31 * 24 * time.Hour)
	fresh := now.Add(-2 * 24 * time.Hour)

	touchPad := func(id string, at time.Time) string {
		dir := filepath.Join(s.cfg.ScratchDir, id)
		file := filepath.Join(dir, "note.txt")
		writeFile(t, file, "data")
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	orphan := touchPad("orphan", fresh)
	stale := touchPad("stale", old)
	recent := touchPad("recent", fresh)
	running := touchPad("running", old)
	taskLog := background(t, s, "with-task")
	withTask := filepath.Dir(taskLog)
	if err := os.Chtimes(taskLog, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(withTask, old, old); err != nil {
		t.Fatal(err)
	}

	// A failed session listing removes nothing.
	err := s.Sweep(func() (map[string]bool, map[string]bool, error) {
		return nil, nil, errors.New("store down")
	}, 30*24*time.Hour)
	if err == nil {
		t.Fatal("Sweep with failing listing returned nil error")
	}
	for _, dir := range []string{orphan, stale, recent, running, withTask} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("failed Sweep removed %s: %v", dir, err)
		}
	}

	keep := map[string]bool{"stale": true, "recent": true, "running": true, "with-task": true}
	active := map[string]bool{"running": true}
	err = s.Sweep(func() (map[string]bool, map[string]bool, error) {
		return keep, active, nil
	}, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	for _, gone := range []string{orphan, stale} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed: %v", gone, err)
		}
	}
	for _, kept := range []string{recent, running, withTask} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected %s to stay: %v", kept, err)
		}
	}
}

// Mixed-case custom Session IDs get distinct Scratchpad directories so Forget
// and Sweep for one never remove the other's files on case-insensitive disks.
func TestMixedCaseSessionScratchpadsAreIsolated(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	upperDir, err := s.MakeScratchpad("Project")
	if err != nil {
		t.Fatal(err)
	}
	lowerDir, err := s.MakeScratchpad("project")
	if err != nil {
		t.Fatal(err)
	}
	if upperDir == lowerDir {
		t.Fatalf("Project and project shared scratchpad dir: %s", upperDir)
	}
	writeFile(t, filepath.Join(upperDir, "u.txt"), "upper")
	writeFile(t, filepath.Join(lowerDir, "l.txt"), "lower")

	if err := s.Forget("Project"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upperDir); !os.IsNotExist(err) {
		t.Errorf("expected Project scratchpad removed: %v", err)
	}
	if got := readFile(t, filepath.Join(lowerDir, "l.txt")); got != "lower" {
		t.Errorf("Forget(Project) damaged project scratchpad: %q", got)
	}

	// Sweep keeps mixed-case active/kept sessions by encoded name.
	upperAgain, err := s.MakeScratchpad("Project")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(upperAgain, "u.txt"), "upper2")
	err = s.Sweep(func() (map[string]bool, map[string]bool, error) {
		return map[string]bool{"Project": true}, nil, nil
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upperAgain); err != nil {
		t.Errorf("expected kept Project scratchpad to survive Sweep: %v", err)
	}
	if _, err := os.Stat(lowerDir); !os.IsNotExist(err) {
		t.Errorf("expected orphan project scratchpad removed by Sweep: %v", err)
	}
}
