package harness

import (
	"net/http"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// crashes returns a store with what this one holds now, as a Daemon that is killed
// at this moment leaves it: no Instance that wrote there is alive.
func (s *listedStore) crashes(t *testing.T) *listedStore {
	t.Helper()
	left := newListedStore()
	page, err := s.MemoryStore.List(t.Context(), store.ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range page.Infos {
		loaded, err := s.MemoryStore.Load(t.Context(), info.ID)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := s.MemoryStore.Log(t.Context(), info.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		// What came between the two reads is of a later moment.
		if err := left.Create(t.Context(), info.ID, entries[:loaded.Seq], loaded.Header); err != nil {
			t.Fatal(err)
		}
	}
	return left
}

// startsHeld has the person prompt the Session, whose Run then belongs to the
// Runner and is held at its first write by the store.
func (r *rig) startsHeld(id string, began <-chan struct{}) <-chan posted {
	r.t.Helper()
	prompted := r.posts(contract.RoutePrompt, id, contract.Prompt{Text: "go on"})
	testkit.Receive(r.t, "the first write of the Run", began)
	launched := false
	r.h.sessions.withRun(id, func(run *inFlight) { launched = run.launched })
	if !launched {
		r.t.Fatal("the write that is held is none of a Run that was launched")
	}
	return prompted
}

// A stop that is answered while the Run starts that takes the last stop back is in
// the store. It holds after a crash at that very moment, and after one once the stop
// was repeated and a helper reported. The report waits for the person.
func TestAStopAnsweredAsARunStartsOutlivesACrash(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	s := newHelpers(t, 1, sessions.use)
	s.lookedAround()
	if code := s.stop(s.parent); code != http.StatusAccepted {
		t.Fatalf("the first stop = %d", code)
	}
	testkit.Eventually(t, "the stopped Run to leave nothing to write", func() bool {
		return s.stopNotices(s.parent) == 1 && !slices.Contains(s.h.sessions.unfinishedIDs(), s.parent)
	})
	s.holdsStopped(s.parent, "after the first stop")

	began, goOn := sessions.holdWrite(s.parent)
	t.Cleanup(goOn)
	prompted := s.startsHeld(s.parent, began)
	stops := []<-chan int{s.stopsLater(s.parent), s.stopsLater(s.parent)}
	testkit.Eventually(t, "both stops to be written", func() bool { return s.h.storing.Users(s.parent) == 2 })
	goOn()
	for nth, answer := range stops {
		if code := testkit.Receive(t, "the answer to the stop", answer); code != http.StatusAccepted {
			t.Errorf("stop %d of the Run that starts = %d, want 202", nth+1, code)
		}
	}
	atTheAnswer := sessions.crashes(t)
	testkit.Receive(t, "the answer to the prompt", prompted)
	testkit.Eventually(t, "the parent to rest", func() bool { return !s.h.isAdmitted(s.parent) })

	helper := s.children()[0]
	close(s.release)
	testkit.Eventually(t, "the report to be owed", func() bool { return s.owed(helper) })
	s.stop(s.parent)
	s.holdsStopped(s.parent, "after the repeated stop and the report")
	for when, left := range map[string]*listedStore{"at the answer": atTheAnswer, "after the report": sessions.crashes(t)} {
		next := newOwedRig(t, left)
		next.lookedAround()
		next.holdsStopped(s.parent, "after a crash "+when)
		if got := next.reported(s.parent); len(got) != 0 {
			t.Errorf("after a crash %s the stopped Session was woken with the reports of %q", when, got)
		}
		next.goesOn(s.parent)
		testkit.Eventually(t, "the report once the person goes on", func() bool { return slices.Equal(next.reported(s.parent), []string{helper}) })
	}
}

// A stop that the store does not take as a Run starts is told so, and may be
// repeated until the store has it.
func TestAStopTheStoreDidNotTakeAsARunStartsIsRepeated(t *testing.T) {
	t.Parallel()
	sessions := newListedStore()
	model := testkit.NewFakeModel(testkit.Text("ok"))
	r := newRig(t, model, sessions.use)
	r.lookedAround()
	sessions.leaves(t, core.RunStatusCompleted)
	// The Daemon that left the parent still holds it, which would be the first write.
	r.h.settle(t.Context(), leftParent)
	hold, began, goOn := holdOnce(leftParent)
	t.Cleanup(goOn)
	down := downFor(leftParent)
	sessions.write(func(id string) error { _ = hold(id); return down(id) })
	prompted := r.startsHeld(leftParent, began)
	stopped := r.stopsLater(leftParent)
	goOn()
	if code := testkit.Receive(t, "the answer to the stop", stopped); code != http.StatusServiceUnavailable {
		t.Errorf("the stop while the store is down = %d, want 503", code)
	}
	testkit.Receive(t, "the answer to the prompt", prompted)
	testkit.Eventually(t, "the work to end", func() bool { return !r.h.isAdmitted(leftParent) })
	r.stopsUnstored(leftParent, "repeated while the store is down")
	sessions.write(func(string) error { return nil })
	if code := r.stop(leftParent); code != http.StatusAccepted {
		t.Errorf("the stop repeated once the store is back = %d, want 202", code)
	}
	r.holdsStopped(leftParent, "as the repeated stop is answered")
	if calls := model.Calls(); calls != 0 {
		t.Errorf("the stopped Run called the model %d times", calls)
	}
	heardNothingAfterARestart(t, sessions.crashes(t))
}

// A person may stop a Run that is over before it is noted here that its start took
// the last stop back. The store has that by now, so the new stop is written.
func TestSessionBookWritesTheStopOfARunWhoseStartIsNotNoted(t *testing.T) {
	t.Parallel()
	stopped := map[string]string{contract.SessionHumanStopped: metadataTrue}
	book := newSessionBook()
	read := facts{}.with(stopped, nil)
	book.reset("s", read)
	if err := book.reserve("s"); err != nil {
		t.Fatal(err)
	}
	defer book.done()
	book.remember("s", read, book.changesSoFar())
	book.endAdmission("s")
	book.note("s", stopped)
	if got := book.startWrite("s", nil)[contract.SessionHumanStopped]; got != metadataTrue {
		t.Errorf("the stop to be written is %q", got)
	}
}
