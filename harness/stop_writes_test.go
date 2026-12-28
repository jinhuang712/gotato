package harness

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// holdOnce is a question for a probedStore that holds the next one about the
// Session until goOn is called. began is closed once it is held.
func holdOnce(session string) (ask func(id string) error, began <-chan struct{}, goOn func()) {
	var taken atomic.Bool
	held, proceed := make(chan struct{}), make(chan struct{})
	return func(id string) error {
		if id == session && taken.CompareAndSwap(false, true) {
			close(held)
			<-proceed
		}
		return nil
	}, held, sync.OnceFunc(func() { close(proceed) })
}

// holdWrite holds the next write to the Session until goOn is called. began is
// closed once it is held.
func (s *probedStore) holdWrite(session string) (began <-chan struct{}, goOn func()) {
	ask, began, goOn := holdOnce(session)
	s.write(ask)
	return began, goOn
}

// stopsLater has the person stop the Session, and returns the answer once it is
// there. The Run knows of the stop as stopsLater returns.
func (r *rig) stopsLater(id string) <-chan int {
	r.t.Helper()
	answer := make(chan int, 1)
	go func() { answer <- r.stop(id) }()
	testkit.Eventually(r.t, "the stop to reach the Run", func() (reached bool) {
		r.h.sessions.withRun(id, func(run *inFlight) { reached = run.stopped != nil })
		return reached
	})
	return answer
}

// holdsStopped fails the test unless the Session is stopped here and in the store.
func (r *rig) holdsStopped(id, when string) {
	r.t.Helper()
	if !r.h.personStopped(r.t, id) {
		r.t.Errorf("%s the Session is not stopped here", when)
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != metadataTrue {
		r.t.Errorf("%s the store says of the stop %q", when, got)
	}
}

// holdsNoStop fails the test if the Session is stopped here or in the store.
func (r *rig) holdsNoStop(id, when string) {
	r.t.Helper()
	if r.h.personStopped(r.t, id) {
		r.t.Errorf("%s the Session is still stopped here", when)
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != "" {
		r.t.Errorf("%s the store says of the stop %q", when, got)
	}
}

// A person may take a stop back while the store still writes it. Neither the end
// of that write nor a read meanwhile brings the stop back.
func TestAStopTakenBackWhileItIsWrittenIsOver(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	r := newRig(t, testkit.NewFakeModel(), sessions.use)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	began, goOn := sessions.holdWrite(id)
	t.Cleanup(goOn)
	var writes sync.WaitGroup
	writes.Go(func() { r.h.keep(id, nil) })
	testkit.Receive(t, "the write of the stop", began)
	writes.Go(func() { r.h.keep(id, map[string]string{contract.SessionHumanStopped: ""}) })
	testkit.Eventually(t, "the stop to be taken back", func() bool { return r.h.storing.Users(id) == 2 })
	if _, err := r.h.readFacts(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	goOn()
	writes.Wait()
	r.holdsNoStop(id, "after both writes")
}

// The write of a stop may be so slow that the person goes on and their whole Run
// is over before it lands. It brings the stop back no more.
func TestAStopWrittenAfterThePersonsNextRunIsOver(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), sessions.use)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	ask, began, goOn := holdOnce(id)
	t.Cleanup(goOn)
	sessions.read(ask)
	written := make(chan struct{})
	go func() { defer close(written); r.h.keep(id, nil) }()
	testkit.Receive(t, "the write of the stop", began)
	r.goesOn(id)
	r.rests(id, 1)
	goOn()
	testkit.Receive(t, "the end of the write", written)
	r.holdsNoStop(id, "after the Run")
}

// unheardStore stores a change of the metadata and says that it did not, once
// for each time unheard is set.
type unheardStore struct {
	*listedStore

	unheard atomic.Bool
}

func (s *unheardStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	err := s.listedStore.Append(ctx, id, after, entries, h)
	changes := slices.ContainsFunc(entries, func(e record.Entry) bool { return e.Kind == core.EventKindMetadataChanged })
	if err == nil && changes && s.unheard.CompareAndSwap(true, false) {
		return errors.New("the answer of the store was lost")
	}
	return err
}

// A stop that landed though the store said that it failed is not made again once
// it was read there: another Daemon may have taken it back since.
func TestAStopThatLandedUnheardIsNotMadeAgain(t *testing.T) {
	t.Parallel()
	sessions := &unheardStore{listedStore: newListedStore()}
	r := newRig(t, testkit.NewFakeModel(), func(c *testConfig) { sessions.use(c); c.Store.Records = sessions })
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	sessions.unheard.Store(true)
	r.h.keep(id, nil)
	if f, _ := r.h.sessions.factsOf(id); f.unstored[contract.SessionHumanStopped] != metadataTrue {
		t.Fatalf("after a write that failed %v waits, want the stop", f.unstored)
	}
	if _, err := r.h.readFacts(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	r.holdsStopped(id, "after the write")
	writer, err := store.OpenWriter(t.Context(), sessions, id, "another Daemon")
	if err != nil {
		t.Fatal(err)
	}
	writer.Record().Set(contract.SessionHumanStopped, "")
	if err := writer.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.h.readFacts(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	r.h.keep(id, nil)
	r.holdsNoStop(id, "after another Daemon took it back")
}

// A person may stop the Run that takes their last stop back while the store still
// writes that. The new stop holds, and is stored once it is answered.
func TestAStopOfTheRunThatTakesTheLastBackHolds(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	model, release := blocked(testkit.Text("ok"))
	r := newRig(t, model, sessions.use)
	t.Cleanup(release)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	r.h.keep(id, nil)
	began, goOn := sessions.holdWrite(id)
	t.Cleanup(goOn)
	prompted := r.posts(contract.RoutePrompt, id, contract.Prompt{Text: "go on"})
	testkit.Receive(t, "the write of the Run", began)
	stopped := r.stopsLater(id)
	goOn()
	if code := testkit.Receive(t, "the answer to the stop", stopped); code != http.StatusAccepted {
		t.Fatalf("stop = %d", code)
	}
	r.holdsStopped(id, "as the stop is answered")
	testkit.Receive(t, "the answer to the prompt", prompted)
	testkit.Eventually(t, "the Run to end", func() bool { return !r.h.isAdmitted(id) })
	r.h.keep(id, nil)
	r.holdsStopped(id, "after the Run")
}

// A stop refuses a Run that is only reserved while the store still writes the
// stop: one that started then would take it back.
func TestAStopRefusesAReservedRunBeforeItIsStored(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	pin, pinning, pinned := holdOnce("")
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, func(c *testConfig) {
		sessions.use(c)
		c.Registry = pinsWith(func(models.SessionID, string) (func(), error) { return nil, pin("") })
	})
	t.Cleanup(pinned)
	id := r.create(t.TempDir()).ID
	r.h.stopByPerson(t, id)
	r.h.keep(id, nil)
	prompted := r.posts(contract.RoutePrompt, id, contract.Prompt{Text: "go on"})
	testkit.Receive(t, "the reservation", pinning)
	began, goOn := sessions.holdWrite(id)
	t.Cleanup(goOn)
	stopped := make(chan int, 1)
	go func() { stopped <- r.stop(id) }()
	testkit.Receive(t, "the write of the stop", began)
	pinned()
	r.wantRefused("the prompt", testkit.Receive(t, "the answer to the prompt", prompted), "the user stopped it")
	// The old reservation is gone. Its stop still owns the Session until
	// the write completes, so it cannot accidentally cancel the next Run.
	if r.h.isAdmitted(id) {
		t.Fatal("refused prompt still holds its reservation")
	}
	if err := r.h.reserve(id); err == nil {
		r.h.unreserve(id)
		t.Fatal("the next prompt overtook the unfinished stop")
	}
	goOn()
	if code := testkit.Receive(t, "the answer to the stop", stopped); code != http.StatusAccepted {
		t.Fatalf("stop = %d", code)
	}
	r.holdsStopped(id, "as the stop is answered")
	if calls := model.Calls(); calls != 0 {
		t.Errorf("the refused Run called the model %d times", calls)
	}
}

// The start of a Run is noted after what it stored, even once the Run is over, and
// takes back no stop that came since it was reserved, also one that is stored
// already. The next Run does.
func TestSessionBookKeepsAStopOverTheStartOfItsRun(t *testing.T) {
	t.Parallel()
	stopped, goesOn := map[string]string{contract.SessionHumanStopped: metadataTrue}, map[string]string{contract.SessionHumanStopped: ""}
	for name, isOver := range map[string]bool{"as it goes": false, "once it is over": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			book := newSessionBook()
			read := facts{}.with(stopped, nil)
			book.reset("s", read)
			reserves := func() {
				t.Helper()
				if err := book.reserve("s"); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(book.done)
				book.remember("s", read, book.changesSoFar())
			}
			reserves()
			book.note("s", stopped)
			book.store("s", stopped)
			if isOver {
				book.endAdmission("s")
			}
			book.settle("s", goesOn, nil)
			if held, _ := book.factsOf("s"); !held.humanStopped || held.unstored[contract.SessionHumanStopped] != metadataTrue {
				t.Errorf("after the start of the Run that was stopped, %+v, want the stop to hold and to be stored again", held)
			}
			book.store("s", stopped)
			book.endAdmission("s")
			reserves()
			if isOver {
				book.endAdmission("s")
			}
			book.settle("s", goesOn, nil)
			if held, _ := book.factsOf("s"); held.humanStopped || len(held.unstored) != 0 {
				t.Errorf("after the start of the next Run, %+v, want no stop", held)
			}
		})
	}
}
