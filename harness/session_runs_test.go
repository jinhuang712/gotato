package harness

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host"
)

// isDone reports whether c is closed.
func isDone(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// mustReserve reserves a Run of the Session "s" in l, which is free.
func mustReserve(t *testing.T, l *sessionBook) {
	t.Helper()
	if err := l.reserve("s"); err != nil {
		t.Fatalf("reserve s: %v", err)
	}
}

// A Session has one reservation at a time. Who waits is woken as its Run starts,
// as a Run follows, and as the admission ends.
func TestSessionBookWakesWhoWaitsForARun(t *testing.T) {
	t.Parallel()
	l := newSessionBook()
	mustReserve(t, &l)
	defer l.done()
	if err := l.reserve("s"); !errors.Is(err, host.ErrBusy) {
		t.Fatalf("a second reservation = %v, want %v", err, host.ErrBusy)
	}
	if wait, busy := l.busy("s"); !busy || wait != nil {
		t.Fatalf("before the launch: wait = %v, busy = %t, want no channel and busy", wait, busy)
	}
	l.withRun("s", func(run *inFlight) { run.launched = true })
	for _, step := range []struct {
		what string
		do   func()
		busy bool
	}{
		{"the Run starts", func() { l.runStarted("s", "r1") }, true},
		{"a Run follows", func() { l.runEnded("s", "r1"); l.runStarted("s", "r2") }, true},
		{"the admission ends", func() {
			if !l.endAdmission("s") {
				t.Error("endAdmission found nothing to end")
			}
		}, false},
	} {
		wait, _ := l.busy("s")
		if wait == nil || isDone(wait) {
			t.Fatalf("before %s there is nothing to wait for", step.what)
		}
		step.do()
		if _, busy := l.busy("s"); !isDone(wait) || busy != step.busy {
			t.Fatalf("after %s: woken = %t, busy = %t, want woken and %t", step.what, isDone(wait), busy, step.busy)
		}
	}
	if l.endAdmission("s") || len(l.admittedIDs()) != 0 || l.untilChange("s") != nil {
		t.Error("the ended admission left something behind")
	}
}

// Prompts that come while the last Run lets go of its Session wait for that.
// One of them gets the reservation, the others are told busy, and one that is
// canceled says so.
func TestSessionBookWakesPromptsAsTheLastRunLetsGo(t *testing.T) {
	t.Parallel()
	r := newRig(t, testkit.NewFakeModel(testkit.Text("ok")), nil)
	h, id := r.h, r.create(t.TempDir()).ID
	r.completes(id, contract.Prompt{Text: "hi"}, 1)
	testkit.Eventually(t, "the admission to end", func() bool { return !h.isAdmitted(id) })
	if err := h.reserve(id); err != nil {
		t.Fatal(err)
	}
	if err := h.sessions.handOver(id); err != nil {
		t.Fatal(err)
	}

	const waiters = 4
	answers := make(chan error, waiters)
	for range waiters {
		go func() { answers <- h.reserveOrWait(t.Context(), id) }()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	canceled := make(chan error, 1)
	go func() { canceled <- h.reserveOrWait(ctx, id) }()
	select {
	case err := <-answers:
		t.Fatalf("a prompt did not wait: %v", err)
	case err := <-canceled:
		t.Fatalf("a prompt did not wait: %v", err)
	case <-time.After(10 * pollEvery):
	}
	cancel()
	if err := <-canceled; !errors.Is(err, context.Canceled) || errors.Is(err, host.ErrBusy) {
		t.Errorf("the canceled wait = %v, want %v", err, context.Canceled)
	}
	h.unreserve(id)
	reserved := 0
	for range waiters {
		switch err := <-answers; {
		case err == nil:
			reserved++
		case !errors.Is(err, host.ErrBusy):
			t.Errorf("a waiting prompt = %v, want %v", err, host.ErrBusy)
		}
	}
	if reserved != 1 {
		t.Fatalf("%d prompts got the reservation, want 1", reserved)
	}
	h.unreserve(id)
}

// A Run that nobody reserved is none of the book's, nor is one whose start is
// read once it has ended.
func TestSessionBookTakesNoRunNobodyReserved(t *testing.T) {
	t.Parallel()
	b := newSessionBook()
	b.runStarted("other", "r3")
	mustReserve(t, &b)
	defer b.done()
	b.runStarted("s", "r1")
	b.runEnded("s", "r1")
	if _, marked := b.runStarted("s", "r1"); marked || b.runOf("s") != "" {
		t.Error("a Run whose start was read late goes again")
	}
	if ids := b.admittedIDs(); !slices.Equal(ids, []string{"s"}) {
		t.Errorf("in flight: %v, want s alone", ids)
	}
}

// A drain refuses new reservations and waits for those there are and for the
// goroutines of the launches, or for its context.
func TestSessionBookDrainWaitsForTheReservations(t *testing.T) {
	t.Parallel()
	l := newSessionBook()
	mustReserve(t, &l)
	hold := make(chan struct{})
	l.goRun(func() { <-hold })
	l.beginDrain()
	if err := l.reserve("other"); !l.isDraining() || !errors.Is(err, host.ErrDraining) || l.isAdmitted("other") {
		t.Fatalf("a reservation in a drain = %v, want %v", err, host.ErrDraining)
	}
	over := make(chan error, 1)
	go func() { over <- l.wait(t.Context()) }()
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, left := range []func(){func() { l.endAdmission("s"); l.done() }, func() { close(hold) }} {
		if err := l.wait(gone); !errors.Is(err, context.Canceled) || err.Error() != "harness: wait for the runs: context canceled" {
			t.Errorf("wait with work left = %v", err)
		}
		select {
		case err := <-over:
			t.Fatalf("the wait ended with work left: %v", err)
		default:
		}
		left()
	}
	if err := <-over; err != nil {
		t.Errorf("wait = %v", err)
	}
}
