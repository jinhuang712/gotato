package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Sweep protects delegated BackgroundExecutor tasks, preserves legacy unencoded
// folders, skips folders recreated after the sweep snapshot, and Forget keeps
// local Scratchpads intact if remote teardown fails.
func TestSweepAndForgetWithBackgroundExecutorAndLegacyFolders(t *testing.T) {
	exec := &fakeSpillExecutor{}
	scratchRoot := t.TempDir()
	s, err := New(Config{
		Workspace:  func(models.SessionID) (string, error) { return t.TempDir(), nil },
		ScratchDir: scratchRoot,
		Executor:   exec,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	// Active BackgroundExecutor task protects its Scratchpad from Sweep even
	// when the folder is stale and absent from keep.
	bgRes := callWithSession(t, s, "BgSess", contract.ToolBash, contract.BashArgs{Command: "sleep 60", Background: true})
	wantStatus(t, bgRes, models.ToolResultStatusOK)
	bgDir, err := s.MakeScratchpad("BgSess")
	if err != nil {
		t.Fatal(err)
	}
	bgLog := filepath.Join(bgDir, "run.log")
	writeFile(t, bgLog, "active")
	stale := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(bgLog, stale, stale)
	_ = os.Chtimes(bgDir, stale, stale)

	// Legacy unencoded folder for a kept mixed-case Session survives Sweep.
	legacyDir := filepath.Join(scratchRoot, "LegacyProj")
	writeFile(t, filepath.Join(legacyDir, "old.txt"), "keep")

	// Orphan folder for a deleted Session is removed by Sweep.
	orphanDir, err := s.MakeScratchpad("DeletedProj")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(orphanDir, "gone.txt"), "orphan")

	// Orphan folder recreated concurrently during Sweep's existing() callback
	// must not be deleted.
	reusedDir, err := s.MakeScratchpad("Reused")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(reusedDir, "before.txt"), "old")

	err = s.Sweep(func() (map[string]bool, map[string]bool, error) {
		// Simulate Session "Reused" being recreated and touching its Scratchpad
		// after the sweep snapshot was taken.
		dir, mkErr := s.MakeScratchpad("Reused")
		if mkErr != nil {
			return nil, nil, mkErr
		}
		writeFile(t, filepath.Join(dir, "after.txt"), "new")
		return map[string]bool{"LegacyProj": true}, nil, nil
	}, time.Hour)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	for _, mustExist := range []string{
		bgLog,
		filepath.Join(legacyDir, "old.txt"),
		filepath.Join(reusedDir, "after.txt"),
	} {
		if _, err := os.Stat(mustExist); err != nil {
			t.Errorf("Sweep removed protected file %s: %v", mustExist, err)
		}
	}
	if _, err := os.Stat(orphanDir); !os.IsNotExist(err) {
		t.Errorf("Sweep did not remove orphan %s: %v", orphanDir, err)
	}

	// If remote ForgetSession fails, Forget must leave the local Scratchpad intact.
	exec.mu.Lock()
	exec.forgetErr = errors.New("remote teardown unavailable")
	exec.mu.Unlock()
	if err := s.Forget("BgSess"); err == nil {
		t.Fatal("Forget succeeded despite remote ForgetSession error")
	}
	if _, err := os.Stat(bgLog); err != nil {
		t.Errorf("Forget removed local Scratchpad after remote ForgetSession failed: %v", err)
	}
}

func callWithSession(t *testing.T, s *Sandbox, session models.SessionID, id string, args any) models.ToolResult {
	t.Helper()
	r, err := callWith(t, s, toolCall{session: session, id: id, args: args})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A scratch directory that cannot be read is an error, not a clean sweep.
func TestSweepSaysThatItCouldNotRead(t *testing.T) {
	s, _ := newTestSandbox(t)
	if err := os.RemoveAll(s.cfg.ScratchDir); err != nil {
		t.Fatal(err)
	}
	writeFile(t, s.cfg.ScratchDir, "no folder")
	if err := s.Sweep(nil, time.Hour); err == nil {
		t.Error("Sweep of a scratch directory that is no folder succeeded")
	}
}
