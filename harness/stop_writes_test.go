package harness

import (
	"net/http"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// holdWrite holds the next write to the Session until goOn is called. began is
// closed once it is held.
func (s *probedStore) holdWrite(session string) (began <-chan struct{}, goOn func()) {
	held, proceed := make(chan struct{}), make(chan struct{})
	once := sync.OnceFunc(func() { close(held); <-proceed })
	s.write(func(id string) error {
		if id == session {
			once()
		}
		return nil
	})
	return held, sync.OnceFunc(func() { close(proceed) })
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
	if r.h.personStopped(t, id) {
		t.Error("the Session is still stopped here")
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != "" {
		t.Errorf("the store says of the stop %q", got)
	}
}

// A person may stop the Run that takes their last stop back while the store still
// writes that. The new stop holds.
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
	// abortSession begins with this, and ends the Run after it.
	r.h.keep(id, map[string]string{contract.SessionHumanStopped: metadataTrue})
	goOn()
	if got := testkit.Receive(t, "the answer to the prompt", prompted); got.status != http.StatusAccepted {
		t.Fatalf("prompt = %d %+v", got.status, got.errorBody)
	}
	if !r.h.personStopped(t, id) {
		t.Error("the Session is not stopped while the Run goes")
	}
	release()
	testkit.Eventually(t, "the Run to end", func() bool { return !r.h.isAdmitted(id) })
	r.h.keep(id, nil)
	if !r.h.personStopped(t, id) {
		t.Error("the Session is not stopped after the Run")
	}
	if got := r.metadata(id)[contract.SessionHumanStopped]; got != metadataTrue {
		t.Errorf("the store says of the stop %q", got)
	}
}

// The start of a Run is noted after what it stored, and takes back no stop that
// came since it was reserved, also one that is stored already. The next Run does.
func TestSessionBookKeepsAStopOverTheStartOfItsRun(t *testing.T) {
	t.Parallel()
	stopped, goesOn := map[string]string{contract.SessionHumanStopped: metadataTrue}, map[string]string{contract.SessionHumanStopped: ""}
	book := newSessionBook()
	book.reset("s", facts{}.with(stopped, nil))
	reserves := func() {
		t.Helper()
		if err := book.reserve("s"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(book.done)
	}
	reserves()
	book.note("s", stopped)
	book.store("s", stopped)
	book.settle("s", goesOn, nil)
	if held, _ := book.factsOf("s"); !held.humanStopped || held.unstored[contract.SessionHumanStopped] != metadataTrue {
		t.Errorf("after the start of the Run that was stopped, %+v, want the stop to hold and to be stored again", held)
	}
	book.store("s", stopped)
	book.endAdmission("s")
	reserves()
	book.settle("s", goesOn, nil)
	if held, _ := book.factsOf("s"); held.humanStopped || len(held.unstored) != 0 {
		t.Errorf("after the start of the next Run, %+v, want no stop", held)
	}
}
