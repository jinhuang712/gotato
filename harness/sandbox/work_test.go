package sandbox

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// atHome is a Sandbox whose data directory lies in home, as that of a Daemon
// does, and whose Sessions work in ws, or in the folder made for them when it
// is empty.
func atHome(t *testing.T, home, ws string) (s *Sandbox, data string) {
	t.Helper()
	data = filepath.Join(home, ".gotato")
	s, err := New(Config{
		Workspace:        func(models.SessionID) (string, error) { return ws, nil },
		DataDir:          data,
		ScratchDir:       filepath.Join(data, "scratch"),
		DefaultWorkspace: filepath.Join(data, "workspace"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s, data
}

// What the Daemon keeps is nobody's work, whether a command or a file tool
// changes it, also when the workspace is the home folder that holds the data
// directory.
func TestWhatTheDaemonKeepsIsNoWork(t *testing.T) {
	t.Parallel()
	home := realDir(t)
	s, data := atHome(t, home, home)
	writeFile(t, filepath.Join(data, "sessions", "s.jsonl"), "x\n")
	r := call(t, s, contract.ToolBash, contract.BashArgs{
		Command: "echo n > $GOTATO_SCRATCHPAD/notes; echo y >> .gotato/sessions/s.jsonl; echo n > mine",
	})
	want := []contract.ChangedFile{{Path: filepath.Join(home, "mine"), Created: true}}
	if got := changedOf(t, r.Metadata); !slices.Equal(got, want) {
		t.Errorf("changed = %+v, want %+v", got, want)
	}
	for path, mark := range map[string]string{
		"$GOTATO_SCRATCHPAD/more":    "true",
		".gotato/attachments/a.txt":  "true",
		".gotato/scratch/other/file": "true",
		"yours":                      "",
	} {
		r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: path, Content: "x\n"})
		wantStatus(t, r, models.ToolResultStatusOK)
		if got := r.Metadata[contract.MetaScratchpad]; got != mark {
			t.Errorf("%s is marked %q, want %q", path, got, mark)
		}
	}
}

// A folder inside the data directory that a Session works in holds its work:
// the one made for the Sessions without a folder, and any other.
func TestAWorkspaceInTheDataDirectoryIsWork(t *testing.T) {
	t.Parallel()
	home := realDir(t)
	for name, ws := range map[string]string{
		"workspace": "",
		"other":     filepath.Join(home, ".gotato", "other"),
	} {
		s, data := atHome(t, home, ws)
		in := filepath.Join(data, name)
		writeFile(t, filepath.Join(in, "kept"), "x\n")
		r := call(t, s, contract.ToolBash, contract.BashArgs{Command: "echo x > made; echo x > $GOTATO_SCRATCHPAD/notes"})
		want := []contract.ChangedFile{{Path: filepath.Join(in, "made"), Created: true}}
		if got := changedOf(t, r.Metadata); !slices.Equal(got, want) {
			t.Errorf("%s: changed = %+v, want %+v", name, got, want)
		}
		r = call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "written", Content: "x\n"})
		wantPathMetadata(t, r, filepath.Join(in, "written"), "")
	}
}

// A link does not take a file out of the work or into it: where it lies decides.
func TestALinkMakesNoWork(t *testing.T) {
	t.Parallel()
	home := realDir(t)
	s, _ := atHome(t, home, home)
	outside := realDir(t)
	wantStatus(t, call(t, s, contract.ToolBash, contract.BashArgs{
		Command: "ln -s '" + outside + "' $GOTATO_SCRATCHPAD/out; ln -s $GOTATO_SCRATCHPAD in",
	}), models.ToolResultStatusOK)
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "$GOTATO_SCRATCHPAD/out/a", Content: "x\n"})
	wantPathMetadata(t, r, filepath.Join(outside, "a"), "")
	r = call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "in/b", Content: "x\n"})
	wantPathMetadata(t, r, filepath.Join(home, ".gotato", "scratch", string(testSession), "b"), "true")
}
