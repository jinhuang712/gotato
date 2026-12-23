package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

type fakeClock struct {
	mu  sync.Mutex
	cur time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	c.cur = t
	c.mu.Unlock()
}

// intervalFiringEnded reports whether an interval schedule completed a Run and can
// fire again. The outcome is recorded before the firing ends, and a tick
// between the two is skipped as an overlap.
func intervalFiringEnded(s *scheduler) bool {
	items, _ := s.book.read()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range items {
		if item.Kind == contract.ScheduleKindInterval && !s.running[item.ID] && item.LastStatus == string(core.RunStatusCompleted) {
			return true
		}
	}
	return false
}

func TestSchedulerAfterEveryCronAndRoutes(t *testing.T) {
	t.Parallel()
	clk := &fakeClock{cur: time.Date(2026, 6, 15, 8, 50, 0, 0, time.UTC)}
	var onceRuns, everyRuns, cronRuns atomic.Int32

	r, _ := newFuncRig(t, func(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := testkit.UserText(req)
		results := testkit.ToolResults(req)
		switch {
		case strings.Contains(user, "[spawn_callback"):
			return testkit.Text("parent-got-scheduled-callback"), nil
		case strings.Contains(user, "setup-schedules") && len(results) == 0:
			return testkit.ToolCalls(
				models.ToolCall{ID: "sc-once", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "ping-once", After: "10m"})},
				models.ToolCall{ID: "sc-every", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "ping-every", Every: "5m", Mode: contract.SpawnModeDetach})},
				models.ToolCall{ID: "sc-cron", ToolID: contract.ToolSpawn, Arguments: spawnCallJSON(t, contract.SpawnArgs{Prompt: "ping-cron", Cron: "0 9 * * *", Mode: contract.SpawnModeDetach})},
			), nil
		case strings.Contains(user, "setup-schedules"):
			return testkit.Text("all-scheduled"), nil
		case strings.Contains(user, "ping-once"):
			onceRuns.Add(1)
			return testkit.Text("once-done"), nil
		case strings.Contains(user, "ping-every"):
			everyRuns.Add(1)
			return testkit.Text("every-done"), nil
		case strings.Contains(user, "ping-cron"):
			cronRuns.Add(1)
			return testkit.Text("cron-done"), nil
		default:
			return testkit.Text("ok"), nil
		}
	}, nil)
	r.h.setClock(clk.now)

	parent := r.create(t.TempDir())
	if status, _ := r.prompt(parent.ID, contract.Prompt{Text: "setup-schedules"}); status != http.StatusAccepted {
		t.Fatalf("prompt = %d", status)
	}
	eventually(t, "setup done", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 1 })

	cli := client.New(client.Config{BaseURL: r.server.URL})
	schedules, err := cli.Schedules(t.Context())
	if err != nil || len(schedules) != 3 {
		t.Fatalf("Schedules = %+v, err=%v (want 3)", schedules, err)
	}
	if leases := r.h.Leases(); leases.Schedules != 3 {
		t.Fatalf("Leases.Schedules = %d, want 3", leases.Schedules)
	}
	if onceRuns.Load() != 0 || everyRuns.Load() != 0 || cronRuns.Load() != 0 {
		t.Fatalf("schedules fired early: once=%d every=%d cron=%d", onceRuns.Load(), everyRuns.Load(), cronRuns.Load())
	}

	// Advance +6m: only every(5m) fires. Wait for it to finish before advancing so overlap protection does not skip tick 2.
	clk.set(clk.now().Add(6 * time.Minute))
	r.h.orch.sched.poke()
	eventually(t, "first every tick", func() bool {
		if everyRuns.Load() != 1 {
			return false
		}
		return intervalFiringEnded(r.h.orch.sched)
	})
	if onceRuns.Load() != 0 || cronRuns.Load() != 0 {
		t.Fatalf("unexpected early fire at +6m: once=%d cron=%d", onceRuns.Load(), cronRuns.Load())
	}

	// Advance to 09:01: once(10m -> 09:00), cron(09:00), and second every(09:00) all fire.
	clk.set(time.Date(2026, 6, 15, 9, 1, 0, 0, time.UTC))
	r.h.orch.sched.poke()
	eventually(t, "all due schedules fire", func() bool {
		return onceRuns.Load() == 1 && everyRuns.Load() == 2 && cronRuns.Load() == 1
	})
	eventually(t, "parent notified by once schedule", func() bool { return r.runsEnded(parent.ID, core.RunStatusCompleted) == 2 })

	// Delete recurring schedules via HTTP client and verify leases drop to 0.
	for _, sc := range schedules {
		if err := cli.DeleteSchedule(t.Context(), sc.ID); err != nil {
			t.Fatalf("DeleteSchedule(%s): %v", sc.ID, err)
		}
	}
	if err := cli.DeleteSchedule(t.Context(), "sched-missing"); err == nil {
		t.Fatal("DeleteSchedule(missing) succeeded, want 404 error")
	}
	if leases := r.h.Leases(); leases.Schedules != 0 {
		t.Fatalf("Leases.Schedules after delete = %d, want 0", leases.Schedules)
	}
}

func TestSchedulerStartupRecovery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	past := time.Now().Add(-2 * time.Hour)
	onceInfo := contract.ScheduleInfo{
		ID:        "sched-once1",
		Kind:      contract.ScheduleKindOnce,
		Expr:      "10m",
		Prompt:    "missed once",
		Mode:      contract.SpawnModeDetach,
		NextRunAt: past,
		Enabled:   true,
	}
	intInfo := contract.ScheduleInfo{
		ID:        "sched-int1",
		Kind:      contract.ScheduleKindInterval,
		Expr:      "30m",
		Prompt:    "missed recurring",
		Mode:      contract.SpawnModeDetach,
		NextRunAt: past,
		Enabled:   true,
	}
	seed := []*scheduleEntry{
		{ScheduleInfo: onceInfo},
		{ScheduleInfo: intInfo},
	}
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, schedulesFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	r, _ := newFuncRig(t, func(_ context.Context, _ models.ModelRequest) (testkit.Script, error) {
		calls.Add(1)
		return testkit.Text("ok"), nil
	}, func(c *testConfig) {
		c.DataDir = dir
	})

	once, _ := r.scheduled("sched-once1")
	if once.Enabled || once.LastStatus != contract.CauseInterrupted || !once.NextRunAt.IsZero() {
		t.Fatalf("missed once recovery = %+v, want disabled interrupted", once)
	}
	rec, _ := r.scheduled("sched-int1")
	if !rec.Enabled || !rec.NextRunAt.After(time.Now().Add(-time.Second)) {
		t.Fatalf("missed interval recovery = %+v, want enabled with future NextRunAt", rec)
	}
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("startup recovery replayed %d missed runs, want 0", calls.Load())
	}
}

func TestSpawnScheduleValidationRejectsInvalidArgs(t *testing.T) {
	t.Parallel()
	r, _ := newFuncRig(t, func(_ context.Context, _ models.ModelRequest) (testkit.Script, error) {
		return testkit.Text("ok"), nil
	}, nil)
	s := r.create(t.TempDir())

	bad := []struct {
		args contract.SpawnArgs
		want string
	}{
		{contract.SpawnArgs{Prompt: "x", After: "1m", Mode: contract.SpawnModeWait}, "mode='wait' cannot be combined"},
		{contract.SpawnArgs{Prompt: "x", After: "1m", Every: "5m"}, "at most one of after, every, or cron"},
		{contract.SpawnArgs{Prompt: "x", After: "100ms"}, "invalid after duration"},
		{contract.SpawnArgs{Prompt: "x", Every: "9999h"}, "invalid every duration"},
		{contract.SpawnArgs{Prompt: "x", Cron: "not a cron"}, "5 fields"},
		{contract.SpawnArgs{Prompt: "x", Mode: "bogus"}, "invalid mode"},
		{contract.SpawnArgs{Prompt: "x", Context: "bogus"}, "invalid context"},
	}
	for _, tc := range bad {
		res, err := r.h.runSpawn(t.Context(), models.ToolUse{
			SessionID: models.SessionID(s.ID),
			Arguments: spawnCallJSON(t, tc.args),
		}, nil)
		if err != nil || res.Status != models.ToolResultStatusFailed || !strings.Contains(res.SafeError, tc.want) {
			t.Errorf("args %+v: got %+v err=%v, want failure containing %q", tc.args, res, err, tc.want)
		}
	}
}

// A save writes through a temporary file of its own: what another writer has
// under the name saves once shared stays as it is and is in no one's way.
func TestScheduleFileSaveSharesNoTemporaryFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "data")
	path := filepath.Join(dir, schedulesFile)
	book := scheduleBook{path: path}
	put := func(id string) error {
		return book.change(func(items schedules) bool {
			clear(items)
			items[id] = &scheduleEntry{ID: id}
			return true
		})
	}
	if err := put("sched-first"); err != nil {
		t.Fatalf("save into a missing directory: %v", err)
	}
	other := path + ".tmp"
	if err := os.WriteFile(other, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := put("sched-second"); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(other); err != nil || string(raw) != "half" {
		t.Errorf("the other writer's file holds %q, err=%v, want it untouched", raw, err)
	}
	if stored, err := book.read(); err != nil || len(stored) != 1 || stored["sched-second"] == nil {
		t.Errorf("the file holds %+v, err=%v, want sched-second alone", stored, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != scheduleFilePerm {
			t.Errorf("the file has mode %o, want %o", got, scheduleFilePerm)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Errorf("the directory holds %v, want the file, its lock and the other writer's alone", entries)
	}
}

// What a delete keeps goes to the detached schedules of that Session alone, and
// the file is written only when one of them changes.
func TestKeepMCPOffWritesOnlyWhatChanges(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	s := r.h.orch.sched
	add := func(parent, mode string) string {
		t.Helper()
		info, err := s.add(&scheduleEntry{
			ParentSession: parent, Mode: mode, Kind: contract.ScheduleKindOnce, NextRunAt: time.Now().Add(time.Hour), MCPOff: []string{"fix"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return info.ID
	}
	detached, notify, other := add("p", contract.SpawnModeDetach), add("p", contract.SpawnModeNotify), add("q", contract.SpawnModeDetach)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(s.book.path, old, old); err != nil {
		t.Fatal(err)
	}
	s.keepMCPOff("p", []string{"fix"})
	s.keepMCPOff("none", []string{"more"})
	if info, err := os.Stat(s.book.path); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("the file was written with nothing changed: %v", err)
	}
	s.keepMCPOff("p", []string{"late", "more"})
	stored, err := s.book.read()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][]string{detached: {"late", "more"}, notify: {"fix"}, other: {"fix"}} {
		if entry := stored[id]; entry == nil || !slices.Equal(entry.MCPOff, want) {
			t.Errorf("the file holds %+v, want %q off", entry, want)
		}
	}
}

// A firing whose Session is deleted after the schedule was copied for it has the
// servers the delete kept, and those of its copy once the schedule is gone too.
func TestAFiringCopiedBeforeTheDeleteHasWhatTheDeleteKept(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	s := r.h.orch.sched
	info, err := s.add(&scheduleEntry{
		ParentSession: "gone", Mode: contract.SpawnModeDetach, Kind: contract.ScheduleKindOnce, NextRunAt: time.Now().Add(time.Hour), MCPOff: []string{"fix"},
	})
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.book.read()
	if err != nil {
		t.Fatal(err)
	}
	copied := *items[info.ID]
	s.keepMCPOff("gone", []string{"late", "more"})
	for range 2 {
		off := r.h.scheduledLaunch(copied).caller.mcpOff
		if !slices.Equal(off, []string{"late", "more"}) {
			t.Fatalf("the firing has %q off, want late and more", off)
		}
		// The next launch does not see an edit of what this one was given.
		off[0] = "edited"
	}
	if err := s.cancel(info.ID); err != nil {
		t.Fatal(err)
	}
	if off := r.h.scheduledLaunch(copied).caller.mcpOff; !slices.Equal(off, []string{"fix"}) {
		t.Errorf("with the schedule gone the firing has %q off, want fix", off)
	}
}
