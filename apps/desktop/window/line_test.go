package window

import (
	"context"
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// What the person did right before they closed the window reaches the Daemon: the
// message on its way, the one that waits behind it, and the second turn of a
// switch.
func TestClosingTheWindowLosesNothing(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("first", 0)
	r.say("second", 0)
	turned := make(chan bool, 2)
	taken := make(chan struct{})
	for _, on := range []bool{true, false} {
		r.app.convs.sessions.change(change[[]contract.SessionInfo]{key: "switch", send: func(_ Backend, ctx context.Context) error {
			select {
			case <-taken:
			case <-ctx.Done():
				return ctx.Err()
			}
			turned <- on
			return nil
		}}, func(error) {})
	}
	go func() {
		r.daemon.slow <- nil
		r.daemon.slow <- nil
		close(taken)
	}()
	r.app.Close()
	close(turned)
	var switched []bool
	for on := range turned {
		switched = append(switched, on)
	}
	if !slices.Equal(switched, []bool{true, false}) {
		t.Errorf("the Daemon was told %v, want on and then off", switched)
	}
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	if got := len(r.daemon.messages); got != 2 {
		t.Errorf("the Daemon was sent %d of the two messages", got)
	}
}

// A Daemon that does not answer keeps the window open no longer than closeWait.
func TestClosingTheWindowEnds(t *testing.T) {
	r := slowRig(t)
	r.running()
	r.say("first", 0)
	r.app.Close()
	r.daemon.slow <- nil
}
