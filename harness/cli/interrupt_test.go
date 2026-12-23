package cli

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

// holding is a fake provider's handler that tells when a request arrived and
// then holds the reply open until its request ends or the test does.
type holding struct {
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
}

// newHolding makes a holding handler.
func newHolding() *holding {
	return &holding{arrived: make(chan struct{}), release: make(chan struct{})}
}

// free lets every held reply go.
func (h *holding) free() { close(h.release) }

// ServeHTTP announces the request and waits.
func (h *holding) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	h.once.Do(func() { close(h.arrived) })
	select {
	case <-r.Context().Done():
	case <-h.release:
	}
}

// Control+C stops the Run in flight, as Stop does: the command waits for the
// Run's end, which is printed, and returns the interrupt, exit code 130.
func TestControlCStopsTheRun(t *testing.T) {
	hold := newHolding()
	fakeProvider(t, hold.ServeHTTP)
	// [LIVENESS] the provider's server waits for its handlers, so a held reply is let go before it closes.
	t.Cleanup(hold.free)
	ctx, interrupt := context.WithCancel(context.Background())
	defer interrupt()
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, _, err := invoke(ctx, "", "--temporary", "--json", "wait for me")
		done <- result{out, err}
	}()
	select {
	case <-hold.arrived:
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the provider")
	}
	interrupt()
	var got result
	select {
	case got = <-done:
	case <-time.After(waitLimit):
		t.Fatal("the command did not return after the interrupt")
	}
	if !errors.Is(got.err, errInterrupted) || exitCode(got.err) != 130 {
		t.Fatalf("the error is %v with exit code %d, want the interrupt and 130", got.err, exitCode(got.err))
	}
	events := eventsOf(t, got.out)
	last := events[len(events)-1]
	if last["kind"] != "run_ended" || last["status"] != "canceled" {
		t.Errorf("the last Event = %v, want a canceled run_ended", last)
	}
}

// Control+C in text mode prints no answer for the Run it stopped.
func TestControlCInTextPrintsNoAnswer(t *testing.T) {
	hold := newHolding()
	fakeProvider(t, hold.ServeHTTP)
	// [LIVENESS] the provider's server waits for its handlers, so a held reply is let go before it closes.
	t.Cleanup(hold.free)
	ctx, interrupt := context.WithCancel(context.Background())
	defer interrupt()
	done := make(chan error, 1)
	var out string
	go func() {
		var err error
		out, _, err = invoke(ctx, "", "--temporary", "wait for me")
		done <- err
	}()
	select {
	case <-hold.arrived:
	case <-time.After(waitLimit):
		t.Fatal("the request never reached the provider")
	}
	interrupt()
	select {
	case err := <-done:
		if !errors.Is(err, errInterrupted) || out != "" {
			t.Errorf("error %v, printed %q, want the interrupt and nothing", err, out)
		}
	case <-time.After(waitLimit):
		t.Fatal("the command did not return after the interrupt")
	}
}
