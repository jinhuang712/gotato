package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// One frozen peer must not serialize concurrent looks or stall subsequent
// requests behind repeated timeouts, while healthy peers still report in parallel.
func TestFrozenPeerCoalescesAndBacksOff(t *testing.T) {
	t.Parallel()
	run, err := os.MkdirTemp("/tmp", "gpf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	frozenSock := filepath.Join(run, "frozen.sock")
	healthySock := filepath.Join(run, "healthy.sock")

	var frozenHits atomic.Int32
	serveOn(t, frozenSock, http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		frozenHits.Add(1)
		<-req.Context().Done()
	}))

	r := newRig(t, nil, func(c *testConfig) {
		c.Peers = func() []string { return []string{frozenSock, healthySock} }
	})
	serveOn(t, healthySock, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(contract.Status{
			DataDir: r.h.cfg.DataDir,
			Running: []contract.RunningSession{{ID: "s-healthy", Title: "Healthy"}},
		})
	}))

	// Wait out any background look in flight, clear backoff, and reset counter so
	// the 6 concurrent looks race on a fresh probe.
	r.h.look(t.Context())
	r.h.peers.mu.Lock()
	r.h.peers.silentUntil = nil
	r.h.peers.mu.Unlock()
	frozenHits.Store(0)
	start := time.Now()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { r.h.look(t.Context()) })
	}
	wg.Wait()
	elapsed := time.Since(start)
	if elapsed >= 2*askTimeout+500*time.Millisecond {
		t.Fatalf("6 concurrent looks with a frozen peer took %v, want coalesced ~1x askTimeout", elapsed)
	}
	if hits := frozenHits.Load(); hits != 1 {
		t.Fatalf("frozen peer probed %d times across 6 concurrent looks, want 1", hits)
	}
	if got := r.h.runElsewhere("s-healthy"); got.socket != healthySock {
		t.Fatalf("healthy peer run = %+v, want socket %s", got, healthySock)
	}

	// Follow-up look while frozen peer is backed off must return immediately without re-probing it.
	fastStart := time.Now()
	r.h.look(t.Context())
	if fast := time.Since(fastStart); fast >= askTimeout/2 {
		t.Fatalf("backed-off follow-up look took %v, want fast return", fast)
	}
	if hits := frozenHits.Load(); hits != 1 {
		t.Fatalf("frozen peer probed %d times during backoff, want 1", hits)
	}
}
