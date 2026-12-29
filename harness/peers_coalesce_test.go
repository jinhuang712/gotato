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
// requests behind repeated timeouts, while healthy peers still report in parallel,
// and lookFresh bypasses backoff while younger-Daemon ownership is preserved.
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

	// Gate Peers() until the test starts its concurrent wave so the 1s
	// lookAround ticker cannot race with setup and pre-populate backoff.
	var enabled atomic.Bool
	r := newRig(t, nil, func(c *testConfig) {
		c.Peers = func() []string {
			if !enabled.Load() {
				return nil
			}
			return []string{frozenSock, healthySock}
		}
	})
	serveOn(t, healthySock, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(contract.Status{
			DataDir:   r.h.cfg.DataDir,
			StartedAt: r.h.started.Add(time.Minute),
			Running:   []contract.RunningSession{{ID: "s-healthy", Title: "Healthy"}},
		})
	}))

	enabled.Store(true)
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

	// Follow-up look while frozen peer is backed off returns immediately without re-probing it.
	fastStart := time.Now()
	r.h.look(t.Context())
	if fast := time.Since(fastStart); fast >= askTimeout/2 {
		t.Fatalf("backed-off follow-up look took %v, want fast return", fast)
	}
	if hits := frozenHits.Load(); hits != 1 {
		t.Fatalf("frozen peer probed %d times during backoff, want 1", hits)
	}

	// lookFresh bypasses silent-peer backoff so control paths always re-probe.
	r.h.lookFresh(t.Context())
	if hits := frozenHits.Load(); hits < 2 {
		t.Fatalf("lookFresh did not bypass backoff (hits=%d, want >=2)", hits)
	}
}

func TestYoungerPeerOwnershipPreservedDuringBackoff(t *testing.T) {
	t.Parallel()
	run, err := os.MkdirTemp("/tmp", "gpy")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	youngerSock := filepath.Join(run, "younger.sock")

	var freeze atomic.Bool
	var dataDir atomic.Value
	r := newRig(t, nil, func(c *testConfig) {
		c.Peers = func() []string { return []string{youngerSock} }
	})
	dataDir.Store(r.h.cfg.DataDir)
	serveOn(t, youngerSock, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if freeze.Load() {
			<-req.Context().Done()
			return
		}
		_ = json.NewEncoder(w).Encode(contract.Status{
			DataDir:   dataDir.Load().(string),
			StartedAt: r.h.started.Add(time.Minute),
		})
	}))

	// First look observes younger peer.
	r.h.lookFresh(t.Context())
	if !r.h.sched.leftToYounger.Load() {
		t.Fatal("expected younger peer to hold schedule ownership")
	}

	// Peer freezes: both failing probe and backed-off look must retain leftToYounger.
	freeze.Store(true)
	r.h.lookFresh(t.Context())
	if !r.h.sched.leftToYounger.Load() {
		t.Fatal("leftToYounger cleared when younger peer timed out")
	}
	r.h.look(t.Context())
	if !r.h.sched.leftToYounger.Load() {
		t.Fatal("leftToYounger cleared during younger peer backoff")
	}
}

func TestMergePeerProbesPrefersLiveOverCachedRegardlessOfOrder(t *testing.T) {
	t.Parallel()
	const dataDir = "/data"
	started := time.Now().Add(-time.Minute)
	before := map[string]peerRun{
		"s1": {socket: "/tmp/stale.sock", title: "old"},
		"s2": {socket: "/tmp/stale.sock", title: "kept"},
	}
	live := peerProbe{
		socket: "/tmp/live.sock",
		status: contract.Status{
			DataDir: dataDir,
			Running: []contract.RunningSession{{ID: "s1", Title: "fresh"}},
		},
	}
	skipped := peerProbe{
		socket:  "/tmp/stale.sock",
		skipped: true,
		backed:  silentPeer{until: time.Now().Add(time.Minute)},
	}

	for name, probes := range map[string][]peerProbe{
		"live-then-stale": {live, skipped},
		"stale-then-live": {skipped, live},
	} {
		t.Run(name, func(t *testing.T) {
			got := mergePeerProbes(dataDir, started, before, nil, probes)
			if got.at["s1"].socket != "/tmp/live.sock" || got.at["s1"].title != "fresh" {
				t.Fatalf("s1 = %+v, want live peer", got.at["s1"])
			}
			if got.at["s2"].socket != "/tmp/stale.sock" {
				t.Fatalf("s2 = %+v, want cached stale peer preserved for non-conflicting session", got.at["s2"])
			}
		})
	}
}
