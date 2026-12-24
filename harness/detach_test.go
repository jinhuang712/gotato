package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// detachRig is a rig whose helpers hold their Run while their task says "hold",
// and also past its stop while it says "cling".
type detachRig struct {
	*rig

	// release lets the held helpers finish.
	release func()
	// clings has a value once a helper that clings runs, and one once it was
	// stopped.
	clings chan struct{}
	// leaves closes the socket on which another Daemon reaches this one, when it
	// has any.
	leaves func()
	// tasks are the background tasks of a Daemon of a desk.
	tasks *fakeTasks
}

func newDetachRig(t *testing.T, edit func(*testConfig)) *detachRig {
	t.Helper()
	held := make(chan struct{})
	d := &detachRig{release: sync.OnceFunc(func() { close(held) }), clings: make(chan struct{}, 2)}
	t.Cleanup(d.release)
	d.rig, _ = newFuncRig(t, func(ctx context.Context, req models.ModelRequest) (testkit.Script, error) {
		user := lastUserText(req)
		switch {
		case strings.HasSuffix(user, "\nhold"):
			select {
			case <-held:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case strings.HasSuffix(user, "\ncling"):
			d.clings <- struct{}{}
			<-ctx.Done()
			d.clings <- struct{}{}
			<-held
			return nil, ctx.Err()
		case strings.HasSuffix(user, "read much") && !lastIsToolResult(req):
			return testkit.ToolCalls(models.ToolCall{ID: "much", ToolID: "much", Arguments: json.RawMessage(`{}`)}), nil
		}
		return testkit.Text("did it"), nil
	}, func(c *testConfig) {
		c.Tools = []models.Tool{stubTool{id: "much", body: strings.Repeat("data line ", 12_000)}}
		if edit != nil {
			edit(c)
		}
	})
	return d
}

// spawn plays a spawn call of parent and returns the Session it started.
func (d *detachRig) spawn(parent string, args contract.SpawnArgs) string {
	d.t.Helper()
	res, err := d.h.runSpawn(d.t.Context(), models.ToolUse{SessionID: models.SessionID(parent), Arguments: spawnCallJSON(d.t, args)}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		d.t.Fatalf("spawn = %+v, %v", res, err)
	}
	return res.Metadata[contract.MetaSessionID]
}

func (d *detachRig) detach(parent, child string) {
	d.t.Helper()
	if err := d.h.detachHelper(d.t.Context(), parent, child); err != nil {
		d.t.Fatalf("detach: %v", err)
	}
}

// refuses fails the test unless the detach is refused with why and leaves the
// child related as it was.
func (d *detachRig) refuses(parent, child, why string) {
	d.t.Helper()
	before := d.metadata(child)[contract.SessionSpawnMode]
	if err := d.h.detachHelper(d.t.Context(), parent, child); err == nil || !strings.Contains(err.Error(), why) {
		d.t.Errorf("detach of %s by %s = %v, want a refusal with %q", child, parent, err, why)
	}
	if after := d.metadata(child)[contract.SessionSpawnMode]; after != before {
		d.t.Errorf("a refused detach changed the mode from %q to %q", before, after)
	}
}

func (d *detachRig) remove(id string) {
	d.t.Helper()
	if status := d.do(http.MethodDelete, path(contract.RuntimeRouteSession, id), nil, nil); status/100 != 2 {
		d.t.Fatalf("delete %s = %d", id, status)
	}
}

// callbacks lists the helpers whose report the Session was given, in order, once
// no Run of it is going: a report that woke it is in its Record by then.
func (d *detachRig) callbacks(id string) []string {
	d.t.Helper()
	testkit.Eventually(d.t, "the Session to be idle", func() bool { return !d.h.isAdmitted(id) })
	var from []string
	for _, event := range d.storedOf(id) {
		if e, ok := event.(core.MessageCommitted); ok {
			if _, rest, found := strings.Cut(models.TextOf(e.Message), "[spawn_callback session="); found {
				from = append(from, rest[:strings.IndexAny(rest, " ]")])
			}
		}
	}
	return from
}

func (d *detachRig) ended(id string) {
	d.t.Helper()
	testkit.Eventually(d.t, "the helper's Run", func() bool { return d.runsEnded(id, core.RunStatusCompleted) == 1 && !d.h.isAdmitted(id) })
}

// A background helper that is detached while it runs goes on as a Session of
// its own under the same ID. Its parent stops counting it at once and is never
// woken for it, while another helper still reports. The Run keeps its slot
// until it ends.
func TestADetachedHelperRunsOnAndReportsToNobody(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "hold", Mode: contract.SpawnModeNotify})
	other := d.spawn(parent, contract.SpawnArgs{Prompt: "more\nhold", Mode: contract.SpawnModeNotify})
	if got := d.session(parent).Helpers; got != 2 {
		t.Fatalf("helpers before = %d, want 2", got)
	}

	d.detach(parent, child)
	if got := d.session(parent).Helpers; got != 1 {
		t.Errorf("helpers after = %d, want the other alone", got)
	}
	info := d.session(child)
	if info.SpawnMode != contract.SpawnModeDetach || !info.Running || info.CollabGroup == "" || info.CollabGroup != d.session(parent).CollabGroup {
		t.Errorf("the detached Session = %+v", info)
	}
	if got := d.h.slots.inUse(); got != 2 {
		t.Errorf("slots while both run = %d, want 2", got)
	}

	d.release()
	d.ended(child)
	testkit.Eventually(t, "the other's report", func() bool { return slices.Contains(d.callbacks(parent), other) })
	testkit.Eventually(t, "the slots", func() bool { return d.h.slots.inUse() == 0 })
	// Whatever finds the Run ended now has nothing to report.
	d.h.deliverFound(child, parent, core.RunStatusCompleted, "late")
	d.h.reconcilePendingNotifies("")
	if got := d.callbacks(parent); !slices.Equal(got, []string{other}) {
		t.Errorf("reports = %v, want %s alone", got, other)
	}
	if got := d.h.reports.pending(parent); got != 0 {
		t.Errorf("helpers at the end = %d", got)
	}
}

// What the cache holds of a helper may be older than its detach, and must not
// have its parent woken.
func TestAStaleCacheDoesNotWakeTheParentOfADetachedSession(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "hold", Mode: contract.SpawnModeNotify})
	asOf := d.h.sessions.changesSoFar()
	stale, err := d.h.facts(t.Context(), child)
	if err != nil {
		t.Fatal(err)
	}
	d.detach(parent, child)
	if got := d.h.sessions.remember(child, stale, asOf); got.spawnMode != contract.SpawnModeDetach {
		t.Errorf("a read from before the detach is cached as %q", got.spawnMode)
	}
	d.h.sessions.reset(child, stale)
	d.release()
	d.ended(child)
	d.h.deliverFound(child, parent, core.RunStatusCompleted, "late")
	if got := d.callbacks(parent); len(got) != 0 {
		t.Errorf("reports = %v, want none", got)
	}
}

// A detach that comes while the report is being handed over waits for it, so
// the parent has it once and nothing after the detach.
func TestADetachWaitsForAReportOnItsWay(t *testing.T) {
	t.Parallel()
	var parent atomic.Pointer[string]
	reached, proceed := make(chan struct{}, 1), make(chan struct{})
	d := newDetachRig(t, func(c *testConfig) {
		c.Registry = pinsWith(func(session models.SessionID, _ string) (func(), error) {
			if id := parent.Load(); id != nil && *id == string(session) {
				reached <- struct{}{}
				<-proceed
			}
			return nil, nil
		})
	})
	id := d.create(t.TempDir()).ID
	parent.Store(&id)
	child := d.spawn(id, contract.SpawnArgs{Prompt: "quick", Mode: contract.SpawnModeNotify})
	<-reached

	done := make(chan error, 1)
	go func() { done <- d.h.detachHelper(t.Context(), id, child) }()
	select {
	case err := <-done:
		t.Errorf("detached (%v) while the report was on its way", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(proceed)
	if err := <-done; err != nil {
		t.Fatalf("detach: %v", err)
	}
	if meta := d.metadata(child); meta[contract.SessionNotified] != "true" || meta[contract.SessionSpawnMode] != contract.SpawnModeDetach {
		t.Errorf("metadata after = %v", meta)
	}
	testkit.Eventually(t, "the report", func() bool { return slices.Equal(d.callbacks(id), []string{child}) })
}

// A report that waits its turn while the helper is detached is not given, also
// when the helper is deleted by then and nothing in the store tells of the detach.
func TestADetachAlsoStopsTheReportOfADeletedHelper(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "hold", Mode: contract.SpawnModeNotify})
	d.detach(parent, child)
	turns := &d.h.reports.turns
	unlock := turns.Lock(child)
	d.release()
	d.ended(child)
	testkit.Eventually(t, "the report to wait its turn", func() bool { return turns.Users(child) == 2 })
	reconciled := make(chan struct{})
	go func() { defer close(reconciled); d.h.deliverFound(child, parent, core.RunStatusCompleted, "late") }()
	testkit.Eventually(t, "the second report to wait too", func() bool { return turns.Users(child) == 3 })
	d.remove(child)
	unlock()
	<-reconciled
	testkit.Eventually(t, "the reports to be over", func() bool {
		d.h.reports.mu.Lock()
		defer d.h.reports.mu.Unlock()
		return len(d.h.reports.of) == 0 && turns.Users(child) == 0
	})
	if got := d.callbacks(parent); len(got) != 0 {
		t.Errorf("reports = %v, want none of a detached helper", got)
	}
}

// Only the Session that spawned a helper detaches it, once, and not while its
// spawn call waits for it.
func TestOnlyItsParentDetachesAHelper(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent, stranger := d.create(t.TempDir()).ID, d.create(t.TempDir()).ID
	helper := d.spawn(parent, contract.SpawnArgs{Prompt: "one"})
	sibling := d.spawn(parent, contract.SpawnArgs{Prompt: "two"})
	own := d.spawn(parent, contract.SpawnArgs{Prompt: "three", Mode: contract.SpawnModeDetach})
	const why = "is not a wait or notify helper of"
	d.refuses(stranger, helper, why)
	d.refuses(sibling, helper, why)
	d.refuses(helper, parent, why)
	d.refuses(parent, stranger, why)
	d.refuses(parent, own, why)
	if err := d.h.detachHelper(t.Context(), parent, "nobody"); !isNotFound(err) {
		t.Errorf("detach of an unknown Session = %v", err)
	}
	// The ID of the parent, taken by a Session of another group.
	if err := d.h.runner.SetMetadata(t.Context(), helper, map[string]string{contract.SessionCollabGroup: "another"}); err != nil {
		t.Fatal(err)
	}
	d.refuses(parent, helper, why)

	d.h.waits.beginSpawn(parent, sibling)
	d.refuses(parent, sibling, "still waits for it")
	d.h.waits.endSpawn(sibling)
	d.detach(parent, sibling)
	d.refuses(parent, sibling, why)
}

// An inline helper that answered is detached with what it said, is listed as a
// conversation, still hears from its group, and outlives the stop and the
// deletion of its parent, which takes the helpers that stayed.
func TestADetachedSessionOutlivesItsParent(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child, stays := d.spawn(parent, contract.SpawnArgs{Prompt: "one"}), d.spawn(parent, contract.SpawnArgs{Prompt: "two"})
	before := len(d.storedOf(child))
	d.detach(parent, child)
	if got := len(d.storedOf(child)); got < before {
		t.Errorf("%d Events after the detach, had %d", got, before)
	}
	if helpers := d.helpersOf(parent); len(helpers) != 1 || helpers[0].ID != stays {
		t.Errorf("helpers = %+v, want %s alone", helpers, stays)
	}
	res, err := d.h.runSend(t.Context(), models.ToolUse{SessionID: models.SessionID(parent), Arguments: sendCallJSON(t, contract.SendArgs{To: child, Message: "more\nhold"})}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		t.Fatalf("send = %+v, %v", res, err)
	}
	res, err = d.h.runPeek(t.Context(), models.ToolUse{SessionID: models.SessionID(parent), Arguments: json.RawMessage(`{"session_id":"` + child + `"}`)}, nil)
	if err != nil || res.Status != models.ToolResultStatusOK {
		t.Errorf("peek = %+v, %v", res, err)
	}

	d.stop(parent)
	d.remove(parent)
	if _, err := d.h.Runner().Record(t.Context(), stays); !isNotFound(err) {
		t.Errorf("the helper that stayed is still there: %v", err)
	}
	if !d.session(child).Running {
		t.Error("the detached Session was stopped with its parent")
	}
	d.release()
	testkit.Eventually(t, "both Runs", func() bool { return d.runsEnded(child, core.RunStatusCompleted) == 2 })
	if got := d.runsEnded(child, core.RunStatusCanceled); got != 0 {
		t.Errorf("%d Runs were canceled", got)
	}
}

// A detach that comes while the parent is being deleted with its helpers finds
// the helper gone, and never reports a Session as kept that is then deleted.
func TestADetachWaitsForTheDeletionOfTheParent(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "one"})
	d.spawn(parent, contract.SpawnArgs{Prompt: "cling", Mode: contract.SpawnModeNotify})
	<-d.clings
	deleted, detached := make(chan int, 1), make(chan error, 1)
	go func() { deleted <- d.do(http.MethodDelete, path(contract.RuntimeRouteSession, parent), nil, nil) }()
	<-d.clings
	go func() { detached <- d.h.detachHelper(t.Context(), parent, child) }()
	select {
	case err := <-detached:
		t.Errorf("detached (%v) while the parent was being deleted", err)
	case <-time.After(50 * time.Millisecond):
	}
	d.release()
	if status := <-deleted; status/100 != 2 {
		t.Errorf("delete = %d", status)
	}
	if err := <-detached; !isNotFound(err) {
		t.Errorf("detach = %v, want not found", err)
	}
}

// A report of a helper this Daemon had not cached is kept in the cache as
// given, so one whose mark could not be stored is not given again.
func TestAGivenReportIsCachedAsGiven(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	child, err := d.h.createSpawnedSession(t.Context(), spawnLaunch{
		callerID: parent, group: "g", model: haiku, effort: "low",
		plan: validatedSpawn{mode: contract.SpawnModeNotify, ctxMode: contract.SpawnContextFresh},
	})
	if err != nil {
		t.Fatal(err)
	}
	d.h.sessions.forget(child.ID)
	d.h.deliverFound(child.ID, parent, core.RunStatusCompleted, "done")
	if f, _ := d.h.sessions.factsOf(child.ID); !f.notified {
		t.Error("the report is not cached as given")
	}
	if got := d.callbacks(parent); !slices.Equal(got, []string{child.ID}) {
		t.Errorf("reports = %v, want one of %s", got, child.ID)
	}
}

// A helper forked from a short history holds all of it and may leave. One whose
// parent keeps part of what it reads is refused, and stays a helper that
// reports.
func TestAForkedHelperLeavesOnlyWithItsHistory(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	d.completes(parent, contract.Prompt{Text: "remember 42"}, 1)
	fork := contract.SpawnArgs{Prompt: "one", Context: contract.SpawnContextFork}
	whole := d.spawn(parent, fork)
	d.detach(parent, whole)

	d.completes(parent, contract.Prompt{Text: "read much"}, 2)
	held := contract.SpawnArgs{Prompt: "hold", Context: contract.SpawnContextFork, Mode: contract.SpawnModeNotify}
	bound := d.spawn(parent, held)
	d.refuses(parent, bound, "spawn a new session with context fork and mode detach")
	if got := d.session(parent).Helpers; got != 1 {
		t.Errorf("helpers after a refusal = %d, want 1", got)
	}
	d.release()
	testkit.Eventually(t, "the report", func() bool { return slices.Equal(d.callbacks(parent), []string{bound}) })
	testkit.Eventually(t, "the parent", func() bool { return !d.session(parent).Running })

	d.remove(parent)
	d.completes(whole, contract.Prompt{Text: "still there?"}, 2)
	doc, err := d.h.Runner().Record(t.Context(), whole)
	if err != nil || !slices.ContainsFunc(doc.Messages, func(m models.Message) bool { return models.TextOf(m) == "remember 42" }) {
		t.Errorf("the fork lost what it took over: %v", err)
	}
}

// A helper forked from a compacted history reads what the compaction closed
// over from its parent, and is refused too.
func TestAHelperForkedFromACompactedHistoryStays(t *testing.T) {
	t.Parallel()
	d := newDetachRig(t, nil)
	parent := d.create(t.TempDir()).ID
	big := strings.Repeat("data line ", 12_000)
	d.completes(parent, contract.Prompt{Text: "first " + big}, 1)
	d.completes(parent, contract.Prompt{Text: "second " + big}, 2)
	if status := d.do(http.MethodPost, path(contract.RuntimeRouteCompact, parent), nil, nil); status != http.StatusOK {
		t.Fatalf("compact = %d", status)
	}
	doc, err := d.h.Runner().Record(t.Context(), parent)
	if err != nil || len(doc.Segments) == 0 {
		t.Fatalf("the parent has no Segment: %v", err)
	}
	child := d.spawn(parent, contract.SpawnArgs{Prompt: "one", Context: contract.SpawnContextFork})
	d.refuses(parent, child, "only session "+parent+" holds")
}

// What a fork took over by reference when it began is read from its parent for
// good: a rewind can bring it back after a compaction closed over it.
func TestReadsParentLooksAtWhatAForkBeganWith(t *testing.T) {
	t.Parallel()
	result := func(from models.SessionID) models.Message {
		spilled := &models.SpilledResult{Seq: 7, SessionID: from}
		return models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c", Spilled: spilled}}
	}
	for name, tc := range map[string]struct {
		events []core.Event
		want   bool
	}{
		"nothing":           {[]core.Event{core.SessionCreated{}}, false},
		"short history":     {[]core.Event{core.SessionCreated{Messages: []models.Message{models.UserMessage("hi")}}}, false},
		"a Segment":         {[]core.Event{core.SessionCreated{Segments: []int{1}}}, true},
		"a large result":    {[]core.Event{core.SessionCreated{Messages: []models.Message{result("parent")}}}, true},
		"its own Segment":   {[]core.Event{core.SessionCreated{}, core.SegmentClosed{Segment: core.Segment{Number: 1}}}, false},
		"its own result":    {[]core.Event{core.SessionCreated{}, core.ToolResultCommitted{Message: result("")}}, false},
		"closed over since": {[]core.Event{core.SessionCreated{Segments: []int{1}}, core.CompactionEnded{}}, true},
	} {
		if got := readsParent(tc.events); got != tc.want {
			t.Errorf("%s: readsParent = %v, want %v", name, got, tc.want)
		}
	}
}
