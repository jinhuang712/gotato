package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// listedStore counts how often the Sessions are listed, and fails the listings
// while broken is set. Each listing that was read asks onListed, which has its
// number, before it is answered.
type listedStore struct {
	*probedStore

	listed   atomic.Int32
	broken   atomic.Bool
	onListed func(nth int32)
}

func (s *listedStore) List(ctx context.Context, q store.ListQuery) (store.ListPage, error) {
	nth := s.listed.Add(1)
	if s.broken.Load() {
		return store.ListPage{}, errors.New("the store does not list now")
	}
	page, err := s.probedStore.List(ctx, q)
	if s.onListed != nil {
		s.onListed(nth)
	}
	return page, err
}

// use makes the store that of a desk, which this Harness has for itself.
func (s *listedStore) use(c *testConfig) {
	c.DataDir = ""
	c.Store = store.Store{Records: s, Liveness: s}
	c.Ready = func(h *Harness) { h.shared = false }
}

func newListedStore() *listedStore {
	return &listedStore{probedStore: &probedStore{MemoryStore: store.NewMemoryStore()}}
}

// The Sessions that leaves writes.
const (
	leftParent = "parent"
	leftHelper = "helper"
)

// leaves writes a Session at rest and a background helper of it that has not
// reported, as a Daemon that was killed leaves them: with the helper's Run at
// work, or over.
func (s *listedStore) leaves(t *testing.T, status core.RunStatus) {
	t.Helper()
	writes(t, seedIn(t, s, leftParent, nil))
	helper := seedIn(t, s, leftHelper, map[string]string{contract.SessionParent: leftParent, contract.SessionSpawnMode: contract.SpawnModeNotify})
	head := core.NewHeader(leftHelper, "run-1", 1)
	writes(t, helper, core.RunStarted{Header: head})
	if status != core.RunStatusRunning {
		writes(t, helper, core.RunEnded{Header: head, Status: status})
	}
}

// fillsAPage writes as many Sessions as one page of a list holds, so that those
// written before are on the next.
func (s *listedStore) fillsAPage(t *testing.T) {
	t.Helper()
	for nth := range listLimit {
		writes(t, seedIn(t, s, fmt.Sprint("other", nth), nil))
	}
}

// renames writes to a Session from elsewhere, which moves it to the first page.
func (s *listedStore) renames(t *testing.T, id string) {
	t.Helper()
	writer, err := store.OpenWriter(t.Context(), s, id, "someone")
	if err != nil {
		t.Error(err)
		return
	}
	writer.Record().Set(contract.SessionTitle, "a title")
	if err := writer.Release(t.Context()); err != nil {
		t.Error(err)
	}
}

// newOwedRig is a Harness on the store, whose model answers at once.
func newOwedRig(t *testing.T, s *listedStore) *rig {
	t.Helper()
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil }, s.use)
	return r
}

// hearsOnce waits until leftParent read the report of leftHelper, and expects it
// once.
func (r *rig) hearsOnce() {
	r.t.Helper()
	testkit.Eventually(r.t, "the report", func() bool { return len(r.reported(leftParent)) > 0 })
	testkit.Eventually(r.t, "the helper is marked", func() bool { return r.metadata(leftHelper)[contract.SessionNotified] == metadataTrue })
	r.closes()
	if got := r.reported(leftParent); !slices.Equal(got, []string{leftHelper}) {
		r.t.Errorf("the parent read the reports of %q, want that of the helper once", got)
	}
}

// lookedAround waits until the Harness looked at every Session it started with.
func (r *rig) lookedAround() {
	r.t.Helper()
	testkit.Eventually(r.t, "the look at every Session", func() bool {
		_, complete := r.h.reports.unread("")
		return complete
	})
}

// closes ends the Harness, and with it what goes on beside the requests.
func (r *rig) closes() {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testkit.HangLimit)
	defer cancel()
	if err := r.h.Close(ctx); err != nil {
		r.t.Fatal(err)
	}
}

// rests waits until the nth Run of the Session completed and gave it back.
func (r *rig) rests(id string, nth int) {
	r.t.Helper()
	testkit.Eventually(r.t, "the Run", func() bool { return r.runsEnded(id, core.RunStatusCompleted) == nth && !r.h.isAdmitted(id) })
}

// owed reports whether the parent of the helper is still to get its report.
func (r *rig) owed(helper string) bool {
	r.h.reports.mu.Lock()
	defer r.h.reports.mu.Unlock()
	one := r.h.reports.of[helper]
	return one != nil && one.owed
}

// goesOn has the Session run once more, for a person.
func (r *rig) goesOn(id string) {
	r.t.Helper()
	if status, code := r.prompt(id, contract.Prompt{Text: "go on"}); status != http.StatusAccepted {
		r.t.Fatalf("prompt = %d %s", status, code)
	}
}

// A Run that ends reads no list of the Sessions, however many there are: the
// harness knows whom it owes a report.
func TestTheEndOfARunListsNoSessions(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	r := newOwedRig(t, sessions)
	r.lookedAround()
	id := r.create(t.TempDir()).ID
	before := sessions.listed.Load()
	const runs = 5
	for nth := range runs {
		r.goesOn(id)
		r.rests(id, nth+1)
	}
	r.closes()
	if got := sessions.listed.Load() - before; got != 0 {
		t.Errorf("%d Runs listed the Sessions %d times, want none", runs, got)
	}
}

// stopped stops the parent, and waits until the report of its helper, which ends
// after it, is owed.
func (s *helpers) stopped() {
	s.t.Helper()
	if code := s.stop(s.parent); code/100 != 2 {
		s.t.Fatalf("stop = %d", code)
	}
	testkit.Eventually(s.t, "the parent rests", func() bool { return s.runsEnded(s.parent, core.RunStatusCanceled) == 1 && !s.h.isAdmitted(s.parent) })
	close(s.release)
	testkit.Eventually(s.t, "the report is owed", func() bool { return s.owed(s.children()[0]) })
	if got := s.reported(s.parent); len(got) != 0 {
		s.t.Fatalf("the stopped parent read %q", got)
	}
}

// A person who goes on hears the report that ended while the parent was stopped,
// and the harness lists no Session to find it.
func TestAStoppedParentHearsTheReportOnceThePersonGoesOn(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	s := newHelpers(t, 1, sessions.use)
	s.lookedAround()
	before := sessions.listed.Load()
	s.stopped()
	testkit.Eventually(t, "no report to be on its way to a Session that rests", func() bool { return s.h.reports.pending(s.parent) == 0 })
	s.goesOn(s.parent)
	s.heard(s.rig)
	if got := sessions.listed.Load() - before; got != 0 {
		t.Errorf("the Sessions were listed %d times, want none", got)
	}
	testkit.Eventually(t, "nothing is owed any more", func() bool { return !s.owed(s.children()[0]) })
}

// The person's Run may be over before it is noted here that it took their stop
// back. A stop that they make while it goes holds, also before the store has it.
func TestAStopThatThePersonsRunTookBackIsOver(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	model, release := blocked(testkit.Text("ok"))
	r := newRig(t, model, sessions.use)
	t.Cleanup(release)
	id := r.create(t.TempDir()).ID
	r.goesOn(id)
	testkit.Eventually(t, "the Run", func() bool { return model.Calls() == 1 })
	stopped := map[string]string{contract.SessionHumanStopped: metadataTrue}
	r.h.sessions.store(id, stopped)
	if got, err := r.h.isHumanStopped(t.Context(), id); got || err != nil {
		t.Errorf("after the person went on the Session is stopped = %v, %v", got, err)
	}
	r.h.sessions.note(id, stopped)
	if got, err := r.h.isHumanStopped(t.Context(), id); !got || err != nil {
		t.Errorf("after a stop that is not stored yet the Session is stopped = %v, %v", got, err)
	}
}

// A report that is known to be owed is given also while the store lists nothing.
func TestAReportThatIsOwedNeedsNoList(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.broken.Store(true)
	s := newHelpers(t, 1, sessions.use)
	s.stopped()
	s.goesOn(s.parent)
	s.heard(s.rig)
}

// The watch may miss the end of the Run that was to give an owed report.
func TestAnOwedReportIsGivenThoughTheEndOfTheRunWasMissed(t *testing.T) {
	t.Parallel()
	s := newHelpers(t, 1, newListedStore().use)
	s.lookedAround()
	s.stopped()
	close(s.answer)
	s.h.keep(s.parent, map[string]string{contract.SessionHumanStopped: ""})
	s.h.observe(core.EventsSkipped{Skipped: 1})
	s.heard(s.rig)
}

// A Daemon that could not list the Sessions as it started looks again as a Run
// ends, and once more is enough.
func TestAReportOfTheLastDaemonIsFoundOnceTheStoreListsAgain(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.leaves(t, core.RunStatusCompleted)
	sessions.broken.Store(true)
	r := newOwedRig(t, sessions)
	testkit.Eventually(t, "a look that fails", func() bool { return sessions.listed.Load() == 1 })
	other := r.create(t.TempDir()).ID
	sessions.broken.Store(false)
	r.goesOn(leftParent)
	testkit.Eventually(t, "the report", func() bool { return len(r.reported(leftParent)) == 1 })
	r.lookedAround()
	before := sessions.listed.Load()
	r.goesOn(other)
	r.rests(other, 1)
	r.hearsOnce()
	if got := sessions.listed.Load() - before; got != 0 {
		t.Errorf("a Run after the look that was made good listed the Sessions %d times, want none", got)
	}
}

// What another Daemon left as it went is found also when the store lists nothing
// at that moment.
func TestAReportOfADaemonThatWentIsFoundOnceTheStoreListsAgain(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	r := newOwedRig(t, sessions)
	r.lookedAround()
	sessions.leaves(t, core.RunStatusCompleted)
	sessions.broken.Store(true)
	before := sessions.listed.Load()
	r.h.takeOverReports(map[string]bool{"gone": true}, nil)
	testkit.Eventually(t, "a look that fails", func() bool { return sessions.listed.Load() > before })
	sessions.broken.Store(false)
	r.goesOn(leftParent)
	r.hearsOnce()
}

// A look at every Session that began before another Daemon went does not answer for
// what that one left, also when the look after it fails.
func TestALookAnswersForNoDaemonThatWentSince(t *testing.T) {
	t.Parallel()
	r := newReports()
	began := r.goneSoFar()
	r.daemonWent()
	r.lookedFor(began)
	if _, complete := r.unread(leftParent); complete {
		t.Error("a look from before the Daemon went answers for it")
	}
	r.lookedFor(r.goneSoFar())
	r.lookedFor(began)
	if _, complete := r.unread(leftParent); !complete {
		t.Error("a look from after the Daemon went does not answer for it")
	}
}

// A helper whose Run a killed Daemon left cannot always be ended as the next one
// starts, and reports then as a Run of its parent ends.
func TestAHelperThatCannotBeReadAtTheStartReportsLater(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.leaves(t, core.RunStatusRunning)
	sessions.read(downFor(leftHelper))
	r := newOwedRig(t, sessions)
	r.lookedAround()
	sessions.read(func(string) error { return nil })
	r.goesOn(leftParent)
	r.hearsOnce()
	if got := sessions.listed.Load(); got != 1 {
		t.Errorf("the Sessions were listed %d times, want once", got)
	}
}

// A helper that a person goes on with while the Daemon starts is at work as the
// Daemon looks for reports, and what it owed stays owed.
func TestAHelperAtWorkAtTheStartReportsLater(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.leaves(t, core.RunStatusCompleted)
	proceed := make(chan struct{})
	goOn := sync.OnceFunc(func() { close(proceed) })
	sessions.onListed = func(nth int32) {
		if nth == 1 {
			<-proceed
		}
	}
	model, release := blocked(testkit.Text("more"), testkit.Text("ok"), testkit.Text("ok"))
	r := newRig(t, model, sessions.use)
	t.Cleanup(func() { goOn(); release() })
	r.goesOn(leftHelper)
	testkit.Eventually(t, "the helper's Run", func() bool { return model.Calls() == 1 })
	goOn()
	r.lookedAround()
	release()
	r.rests(leftHelper, 2)
	r.goesOn(leftParent)
	r.hearsOnce()
}

// A helper that is written to while the Daemon looks for reports is not passed
// over, though more Sessions than one page of a list holds lie before it.
func TestAHelperWrittenToDuringTheLookIsNotPassedOver(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.leaves(t, core.RunStatusCompleted)
	sessions.fillsAPage(t)
	sessions.onListed = func(nth int32) {
		if nth == 1 {
			sessions.renames(t, leftHelper)
		}
	}
	newOwedRig(t, sessions).hearsOnce()
}

// A shared store is listed in pages, and a helper that is written to between two
// of them is in neither. The report that is known here to be owed is given then too.
func TestAnOwedReportThatASharedListPassesOverIsGiven(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	sessions.leaves(t, core.RunStatusCompleted)
	sessions.read(downFor(leftParent))
	var passesOver atomic.Bool
	sessions.onListed = func(int32) {
		if passesOver.CompareAndSwap(true, false) {
			sessions.renames(t, leftHelper)
		}
	}
	r, _ := newFuncRig(t, func(context.Context, models.ModelRequest) (testkit.Script, error) { return testkit.Text("ok"), nil },
		func(c *testConfig) { sessions.use(c); c.Ready = nil })
	r.lookedAround()
	testkit.Eventually(t, "the report is owed", func() bool { return r.owed(leftHelper) })
	sessions.read(func(string) error { return nil })
	sessions.fillsAPage(t)
	passesOver.Store(true)
	r.goesOn(leftParent)
	r.hearsOnce()
	if passesOver.Load() {
		t.Error("no list was read as the Run ended, so the test proves nothing")
	}
}

// Another Instance on the store may owe a report, also one that nothing is
// forwarded to. The one that ran the parent gives it, and the other then forgets
// it.
func TestAReportOwedByAnotherInstanceIsGiven(t *testing.T) {
	t.Parallel()
	shared := newSplitStore()
	node := func() *detachRig {
		d := newDetachRig(t, func(c *testConfig) { c.DataDir, c.Store = "", shared })
		d.lookedAround()
		return d
	}
	a, b := node(), node()
	parent, other := a.create(t.TempDir()).ID, a.create(t.TempDir()).ID
	child := a.spawn(parent, contract.SpawnArgs{Prompt: "work\nhold", Mode: contract.SpawnModeNotify})
	b.works(parent)
	a.release()
	a.ended(child)
	testkit.Eventually(t, "the report is owed", func() bool { return a.owed(child) })
	b.release()
	testkit.Eventually(t, "the report", func() bool { return len(b.reported(parent)) > 0 })
	if got := b.callbacks(parent); !slices.Equal(got, []string{child}) {
		t.Errorf("the parent read the reports of %q, want that of %s", got, child)
	}
	testkit.Eventually(t, "the helper is marked", func() bool { return b.metadata(child)[contract.SessionNotified] == metadataTrue })
	a.goesOn(other)
	testkit.Eventually(t, "the first Instance to forget it", func() bool { return !a.owed(child) })
}

// A report that was read is not given again while the store does not take that it
// was, and the next Daemon knows of it too.
func TestAReportWhoseMarkIsNotStoredIsGivenOnce(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	s := newHelpers(t, 1, sessions.use)
	s.queued()
	child := s.children()[0]
	refused := make(chan struct{})
	refuse := sync.OnceFunc(func() { close(refused) })
	down := downFor(child)
	sessions.write(func(id string) error {
		err := down(id)
		if err != nil {
			refuse()
		}
		return err
	})
	close(s.answer)
	testkit.Receive(t, "the mark that is not stored", refused)
	s.rests(s.parent, 1)
	s.h.reconcilePendingNotifies("")
	s.goesOn(s.parent)
	s.rests(s.parent, 2)
	sessions.write(func(string) error { return nil })
	s.closes()
	next := newOwedRig(t, sessions)
	next.lookedAround()
	next.closes()
	if got := next.metadata(child)[contract.SessionNotified]; got != metadataTrue {
		t.Errorf("after the end of the first Daemon the helper is marked %q", got)
	}
	if got := next.reported(s.parent); !slices.Equal(got, []string{child}) {
		t.Errorf("the parent read the reports of %q, want that of the helper once", got)
	}
}
