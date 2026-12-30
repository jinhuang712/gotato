package harness

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/schedule"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// scheduleDesk is Daemons on one data directory, oldest first, with one clock.
type scheduleDesk struct {
	t       *testing.T
	clk     *fakeClock
	dir     string
	run     string
	daemons []*rig

	mu  sync.Mutex
	ran map[string]int
}

func newScheduleDesk(t *testing.T, daemons int) *scheduleDesk {
	t.Helper()
	d := &scheduleDesk{t: t, clk: &fakeClock{cur: time.Now().Round(0)}, dir: t.TempDir(), ran: map[string]int{}}
	// A socket's path has a limit that t.TempDir passes.
	run, err := os.MkdirTemp("/tmp", "gs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	d.run = run
	for range daemons {
		d.start(d.others)
	}
	return d
}

// others are the sockets of the Daemons that run but for the one on socket.
func (d *scheduleDesk) others(socket string) []string {
	sockets, _ := filepath.Glob(filepath.Join(d.run, "*"))
	return slices.DeleteFunc(sockets, func(other string) bool { return other == socket })
}

// start starts one more Daemon, which knows the ones that peers gives for its
// socket.
func (d *scheduleDesk) start(peers func(socket string) []string) *rig {
	d.t.Helper()
	socket := filepath.Join(d.run, string(rune('a'+len(d.daemons))))
	r, _ := newFuncRig(d.t, d.model, func(c *testConfig) {
		c.DataDir = d.dir
		c.Peers = func() []string { return peers(socket) }
	})
	r.h.setClock(d.clk.now)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		d.t.Fatal(err)
	}
	server := &http.Server{Handler: r.h.Handler(), ReadHeaderTimeout: testkit.HangLimit}
	go func() { _ = server.Serve(listener) }()
	d.t.Cleanup(func() { _ = server.Close() })
	d.daemons = append(d.daemons, r)
	return r
}

// model counts the Runs of each prompt, the line after the one that says that a
// schedule sent it.
func (d *scheduleDesk) model(_ context.Context, req models.ModelRequest) (testkit.Script, error) {
	if _, sent, ok := strings.Cut(testkit.UserText(req), "[scheduled_run "); ok {
		d.mu.Lock()
		d.ran[strings.Split(sent, "\n")[1]]++
		d.mu.Unlock()
	}
	return testkit.Text("ok"), nil
}

func (d *scheduleDesk) runs(prompt string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ran[prompt]
}

// add makes a schedule of a detached Session in the Daemon r.
func (d *scheduleDesk) add(r *rig, prompt, kind, expr string, in time.Duration) contract.ScheduleInfo {
	d.t.Helper()
	info, err := r.h.sched.add(&schedule.Entry{
		Kind: kind, Expr: expr, Prompt: prompt, Mode: contract.SpawnModeDetach, NextRunAt: d.clk.now().Add(in)})
	if err != nil {
		d.t.Fatal(err)
	}
	return info
}

// pass lets the time pass, and every Daemon look at the others and at the
// schedules.
func (d *scheduleDesk) pass(by time.Duration) {
	d.clk.set(d.clk.now().Add(by))
	for _, r := range d.daemons {
		r.h.look(d.t.Context())
		r.h.sched.poke()
	}
}

// scheduled is the schedule as the Daemon r lists it.
func (r *rig) scheduled(id string) (contract.ScheduleInfo, bool) {
	r.t.Helper()
	items, err := r.h.sched.list()
	if err != nil {
		r.t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return contract.ScheduleInfo{}, false
}

// Every tick runs once however many Daemons are up, and what one Daemon changes
// is what the other has.
func TestTwoDaemonsShareTheSchedules(t *testing.T) {
	t.Parallel()
	d := newScheduleDesk(t, 2)
	older, younger := d.daemons[0], d.daemons[1]
	once := d.add(older, "once", contract.ScheduleKindOnce, "10m", 10*time.Minute)
	every := d.add(younger, "every", contract.ScheduleKindInterval, "10m", 10*time.Minute)
	for _, r := range d.daemons {
		for _, id := range []string{once.ID, every.ID} {
			if _, ok := r.scheduled(id); !ok {
				t.Errorf("a Daemon does not list %s", id)
			}
		}
	}
	for tick := 1; tick <= 3; tick++ {
		d.pass(10 * time.Minute)
		testkit.Eventually(t, "the tick ran", func() bool {
			info, _ := younger.scheduled(every.ID)
			return d.runs("every") >= tick && info.LastStatus == string(core.RunStatusCompleted) && younger.h.slots.inUse()+older.h.slots.inUse() == 0
		})
	}
	if d.runs("once") != 1 || d.runs("every") != 3 {
		t.Errorf("the schedules ran %d and %d times, want 1 and 3", d.runs("once"), d.runs("every"))
	}

	if err := older.h.sched.cancel(every.ID); err != nil {
		t.Fatal(err)
	}
	kept := d.add(younger, "kept", contract.ScheduleKindOnce, "1h", time.Hour)
	d.pass(10 * time.Minute)
	if _, ok := younger.scheduled(every.ID); ok {
		t.Error("a schedule deleted in one Daemon is back")
	}
	if _, ok := older.scheduled(kept.ID); !ok {
		t.Error("a schedule made in one Daemon is lost")
	}
}

// Two Daemons that do not know of each other see a schedule come due at once,
// and one of them runs it.
func TestTwoDaemonsClaimATickOnce(t *testing.T) {
	t.Parallel()
	const ticks = 8
	d := newScheduleDesk(t, 0)
	alone := func(string) []string { return nil }
	d.start(alone)
	d.start(alone)
	for i := range ticks {
		d.add(d.daemons[0], fmt.Sprint("once-", i), contract.ScheduleKindOnce, "10m", 10*time.Minute)
	}
	d.pass(10 * time.Minute)
	for i := range ticks {
		testkit.Eventually(t, "the schedule ran", func() bool { return d.runs(fmt.Sprint("once-", i)) > 0 })
	}
	testkit.Eventually(t, "the Daemons rest", func() bool {
		return d.daemons[0].h.slots.inUse()+d.daemons[1].h.slots.inUse() == 0
	})
	for i := range ticks {
		if got := d.runs(fmt.Sprint("once-", i)); got != 1 {
			t.Errorf("schedule %d ran %d times, want once", i, got)
		}
	}
}

// A schedule that waits in one Daemon is not missed when another one starts.
func TestAWaitingScheduleOutlivesTheStartOfADaemon(t *testing.T) {
	t.Parallel()
	d := newScheduleDesk(t, 1)
	for range maxConcurrentSpawns {
		d.daemons[0].h.slots.take()
	}
	once := d.add(d.daemons[0], "once", contract.ScheduleKindOnce, "10m", -2*maxScheduleWait)
	younger := d.start(d.others)
	testkit.Eventually(t, "the schedule is settled", func() bool {
		info, _ := younger.scheduled(once.ID)
		return info.LastStatus != ""
	})
	if info, _ := younger.scheduled(once.ID); info.LastStatus != string(core.RunStatusCompleted) || d.runs("once") != 1 {
		t.Errorf("the schedule is %+v and ran %d times, want one completed Run", info, d.runs("once"))
	}
}

// Changes that two Daemons make at once are all kept.
func TestTwoDaemonsChangeTheSchedulesAtOnce(t *testing.T) {
	t.Parallel()
	const each = 8
	d := newScheduleDesk(t, 2)
	var wg sync.WaitGroup
	for _, r := range d.daemons {
		for range each {
			wg.Go(func() {
				_, err := r.h.sched.add(&schedule.Entry{Kind: contract.ScheduleKindOnce, NextRunAt: d.clk.now().Add(time.Hour)})
				if err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if items, err := d.daemons[0].h.sched.list(); err != nil || len(items) != each*len(d.daemons) {
		t.Errorf("%d schedules are left, err=%v, want %d", len(items), err, each*len(d.daemons))
	}
}

// After an upgrade the older Daemon runs no schedule and is not kept alive by
// one, and it takes them back when the younger one is gone.
func TestTheYoungerDaemonHasTheSchedules(t *testing.T) {
	t.Parallel()
	d := newScheduleDesk(t, 2)
	older, younger := d.daemons[0].h, d.daemons[1].h
	d.add(d.daemons[0], "work", contract.ScheduleKindInterval, "10m", 10*time.Minute)
	d.pass(0)
	if got, want := older.Leases().Schedules, 0; got != want {
		t.Errorf("the older Daemon counts %d schedules, want %d", got, want)
	}
	if got, want := younger.Leases().Schedules, 1; got != want {
		t.Errorf("the younger Daemon counts %d schedules, want %d", got, want)
	}
	d.clk.set(d.clk.now().Add(10 * time.Minute))
	if due := older.sched.claimDue(); len(due) != 0 {
		t.Errorf("the older Daemon claims %d schedules", len(due))
	}

	younger.beginDrain()
	older.look(t.Context())
	if got := older.Leases().Schedules; got != 1 {
		t.Errorf("with the younger Daemon ending, the older one counts %d schedules, want 1", got)
	}
	testkit.Eventually(t, "the older Daemon runs it", func() bool { return d.runs("work") == 1 })
}

// The clock decides when a schedule is due, and it is read again within a
// minute: a timer stands still while the computer sleeps.
func TestTheSchedulerReadsTheClockAgain(t *testing.T) {
	t.Parallel()
	now := time.Now().Round(0)
	at := func(in time.Duration) *schedule.Entry {
		return &schedule.Entry{Enabled: true, NextRunAt: now.Add(in)}
	}
	for name, tc := range map[string]struct {
		items schedule.Items
		want  time.Duration
	}{
		"none":           {nil, maxScheduleWait},
		"far off":        {schedule.Items{"a": at(9 * time.Hour)}, maxScheduleWait},
		"soon":           {schedule.Items{"a": at(9 * time.Hour), "b": at(5 * time.Second)}, 5 * time.Second},
		"due and unrun":  {schedule.Items{"a": at(-time.Second)}, maxScheduleWait},
		"soon, disabled": {schedule.Items{"a": {ScheduleInfo: contract.ScheduleInfo{NextRunAt: now.Add(time.Second)}}}, maxScheduleWait},
	} {
		if got := restBefore(tc.items, now); got != tc.want {
			t.Errorf("%s: rest = %s, want %s", name, got, tc.want)
		}
	}
	r := newRig(t, testkit.NewFakeModel(), nil)
	_, next, errMsg := r.h.validateSpawnSchedule(contract.SpawnArgs{After: "1h"})
	if errMsg != "" || next.String() != next.Round(0).String() {
		t.Errorf("the schedule is due at %v %s, want a time of the wall clock alone", next, errMsg)
	}
}

// While the Mac sleeps, nine hours pass on the wall clock alone. On wake
// the next poll must pick up both schedules without replaying missed ticks.
func TestTheFirstPollAfterSleepClaimsOverdueSchedulesOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(), nil)
	synctest.Test(t, func(t *testing.T) {
		// Use the live Runner with a separate, in-memory schedule book.
		s := newScheduler(&Harness{ctx: t.Context(), runner: r.h.runner})
		start := time.Now()
		s.clock = func() time.Time {
			now := time.Now().Round(0)
			if time.Since(start) >= time.Second {
				return now.Add(9 * time.Hour)
			}
			return now
		}
		due := s.now().Add(8 * time.Hour)
		err := s.book.Change(func(items schedule.Items) bool {
			items["once"] = &schedule.Entry{ID: "once", Enabled: true, Kind: contract.ScheduleKindOnce, NextRunAt: due}
			items["repeat"] = &schedule.Entry{ID: "repeat", Enabled: true, Kind: contract.ScheduleKindInterval, Expr: "10m", NextRunAt: due}
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		if !s.rest() || time.Since(start) > time.Minute {
			t.Fatalf("scheduler rested for %v, want at most a minute", time.Since(start))
		}
		if got := s.claimDue(); len(got) != 2 {
			t.Fatalf("claimed %d schedules after wake, want 2", len(got))
		}
		items, err := s.book.Read()
		if err != nil {
			t.Fatal(err)
		}
		if once := items["once"]; once.Enabled || once.RunCount != 1 {
			t.Errorf("once after wake = %+v, want one firing and no next tick", once)
		}
		if repeat := items["repeat"]; !repeat.Enabled || !repeat.NextRunAt.After(s.now()) || repeat.RunCount != 1 {
			t.Errorf("repeat after wake = %+v, want one firing and a future tick", repeat)
		}
	})
}

// A schedule that comes due while every slot is taken runs once one is free.
func TestAScheduleWaitsForASlot(t *testing.T) {
	t.Parallel()
	d := newScheduleDesk(t, 1)
	r := d.daemons[0]
	for range maxConcurrentSpawns {
		r.h.slots.take()
	}
	once := d.add(r, "once", contract.ScheduleKindOnce, "10m", 10*time.Minute)
	d.clk.set(d.clk.now().Add(10 * time.Minute))
	if due := r.h.sched.claimDue(); len(due) != 0 {
		t.Fatalf("%d schedules were claimed with no slot free", len(due))
	}
	if info, _ := r.scheduled(once.ID); !info.Enabled || info.RunCount != 0 {
		t.Errorf("the schedule that waits is %+v", info)
	}
	r.h.releaseSlot()
	testkit.Eventually(t, "the schedule ran", func() bool {
		info, _ := r.scheduled(once.ID)
		return d.runs("once") == 1 && info.LastStatus == string(core.RunStatusCompleted)
	})
}

// A file that cannot be read is neither replaced nor taken for an empty one.
func TestADamagedScheduleFileIsKept(t *testing.T) {
	t.Parallel()
	const damaged = `[{"id":"sched-1","prompt":"precious"`
	d := newScheduleDesk(t, 1)
	r := d.daemons[0]
	path := filepath.Join(d.dir, schedule.File)
	if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := r.h.sched.add(&schedule.Entry{})
	if err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("add = %v, want a refusal", err)
	}
	r.h.sched.cancelForParent("")
	var answer struct{ Message string }
	if status := r.do(http.MethodGet, contract.RouteSchedules, nil, &answer); status < http.StatusInternalServerError || !strings.Contains(answer.Message, schedule.File) {
		t.Errorf("list = %d %q, want an error that names the file", status, answer.Message)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != damaged {
		t.Errorf("the file holds %q, err=%v, want it as it was", raw, err)
	}
}

// The parent of a one-shot schedule that cannot start hears of it.
func TestAScheduleThatCannotStartTellsItsParent(t *testing.T) {
	t.Parallel()
	d := newScheduleDesk(t, 1)
	r := d.daemons[0]
	parent := r.create(t.TempDir()).ID
	info, err := r.h.sched.add(&schedule.Entry{
		Kind: contract.ScheduleKindOnce, Expr: "10m", Prompt: "once", Mode: contract.SpawnModeNotify, ParentSession: parent,
		Model: "nobody/nothing", NextRunAt: d.clk.now().Add(10 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	d.pass(10 * time.Minute)
	testkit.Eventually(t, "the parent hears of it", func() bool { return len(r.reported(parent)) == 1 })
	if got := r.reported(parent)[0]; got != info.ID {
		t.Errorf("the report is from %s, want %s", got, info.ID)
	}
	if info, _ := r.scheduled(info.ID); info.LastStatus != string(core.RunStatusFailed) {
		t.Errorf("the schedule says %q", info.LastStatus)
	}
}

// A tick that could not start leaves no Session in any mode, and its schedule
// names none.
func TestAScheduleThatCannotStartLeavesNoSession(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{contract.SpawnModeNotify, contract.SpawnModeDetach} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			d := newScheduleDesk(t, 1)
			r := d.daemons[0]
			parent := r.create(t.TempDir()).ID
			info, err := r.h.sched.add(&schedule.Entry{
				Kind: contract.ScheduleKindOnce, Expr: "10m", Prompt: "once", Mode: mode, Model: "nobody/nothing",
				ParentSession: parent, NextRunAt: d.clk.now().Add(10 * time.Minute)})
			if err != nil {
				t.Fatal(err)
			}
			d.pass(10 * time.Minute)
			testkit.Eventually(t, "the failure", func() bool {
				info, _ = r.scheduled(info.ID)
				return info.LastStatus == string(core.RunStatusFailed)
			})
			if info.LastSessionID != "" {
				t.Errorf("the schedule names the Session %q, want none", info.LastSessionID)
			}
			if got := r.listAll().Sessions; len(got) != 1 || got[0].ID != parent {
				t.Errorf("the Sessions are %+v, want the parent alone", got)
			}
		})
	}
}

// A tick that a Daemon claimed as it began to end is left to the next one.
func TestATickOfADaemonThatEndsIsGivenBack(t *testing.T) {
	t.Parallel()
	d := newScheduleDesk(t, 1)
	r := d.daemons[0]
	once := d.add(r, "once", contract.ScheduleKindOnce, "10m", 10*time.Minute)
	entry := schedule.Entry{ScheduleInfo: once}
	claim := func(items schedule.Items) bool {
		items[once.ID].Advance(once.NextRunAt)
		items[once.ID].RunCount++
		return true
	}
	if err := r.h.sched.book.Change(claim); err != nil {
		t.Fatal(err)
	}
	r.h.beginDrain()
	r.h.runScheduled(entry)
	if info, _ := r.scheduled(once.ID); !info.Enabled || info.RunCount != 0 || !info.NextRunAt.Equal(once.NextRunAt) {
		t.Errorf("the schedule is %+v, want it due as before", info)
	}
	if d.runs("once") != 0 {
		t.Error("the Daemon that ends ran it")
	}
}
