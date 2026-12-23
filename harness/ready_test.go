package harness

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// Config.Ready has the whole Harness before anything the Harness starts calls
// back, so the functions of a Config can ask it.
func TestReadyComesBeforeTheWorkInTheBackground(t *testing.T) {
	t.Parallel()
	var ready atomic.Pointer[Harness]
	swept := make(chan *Harness, 1)
	r := newRig(t, testkit.NewFakeModel(), func(cfg *testConfig) {
		cfg.Ready = func(h *Harness) {
			if _, err := h.Workspace("nobody"); err == nil {
				t.Error("the Harness knows a Session that is not there")
			}
			ready.Store(h)
		}
		cfg.SweepScratch = func(func() (keep, active map[string]bool, err error), time.Duration) error {
			select {
			case swept <- ready.Load():
			default:
			}
			return nil
		}
	})
	if got := <-swept; got == nil || got != r.h {
		t.Errorf("the first sweep ran with %p ready, want %p", got, r.h)
	}
}
