package main

import (
	"testing"
	"time"
)

// TestServeHonorsTimeout verifies --timeout bounds the serve lifetime; without
// it the command would block until a signal.
func TestServeHonorsTimeout(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	done := make(chan int, 1)
	go func() {
		code, _, _ := h.run("serve", "--addr", "127.0.0.1:0", "--timeout", "30ms", "--drain-timeout", "1ms", "--jsonl")
		done <- code
	}()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("serve exit = %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not honor --timeout")
	}
}

// TestServeTakesTheWarmSessionFlags verifies the flags of the warm Session
// parse: a TTL (a negative one keeps no Session in memory) and the switch that
// turns the idle compaction off. A bad duration is a usage error.
func TestServeTakesTheWarmSessionFlags(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	code, _, errOut := h.run("serve", "--addr", "127.0.0.1:0", "--timeout", "30ms", "--drain-timeout", "1ms", "--warm-ttl", "-1s", "--no-idle-compaction", "--jsonl")
	if code != ExitOK {
		t.Fatalf("serve exit = %d: %s", code, errOut)
	}
	if code, _, _ := h.run("serve", "--warm-ttl", "soon"); code != ExitUsage {
		t.Fatalf("serve --warm-ttl soon exit = %d, want %d", code, ExitUsage)
	}
}

func TestServeTakesTheAdvertiseAndForwardFlags(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	code, _, errOut := h.run("serve", "--addr", "127.0.0.1:0", "--timeout", "30ms", "--drain-timeout", "1ms", "--advertise", "http://127.0.0.1:0", "--forward", "--jsonl")
	if code != ExitOK {
		t.Fatalf("serve exit = %d: %s", code, errOut)
	}
}
