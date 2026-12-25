package adapter

import (
	"context"
	"io"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/eval/trace"
)

// traceOf is the trace of the Events in the file at path, printed in pieces as
// a pipe gives them.
func traceOf(t *testing.T, path string) trace.Trace {
	t.Helper()
	const piece = 1000
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	log := &eventLog{file: io.Discard}
	for len(raw) > 0 {
		n, err := log.Write(raw[:min(piece, len(raw))])
		if err != nil {
			t.Fatal(err)
		}
		raw = raw[n:]
	}
	return parseGotato(log.events)
}

// The provider refuses requests that come too fast and names a wait, so a trial
// that plays beside others may wait for most of its limit. The agent keeps the
// whole of its time, and is stopped when that is used.
func TestAWaitForTheProviderIsNotTheAgentsTime(t *testing.T) {
	const (
		limit = 5 * time.Minute
		wait  = time.Minute
	)
	synctest.Test(t, func(t *testing.T) {
		limited, stop := context.WithCancel(t.Context())
		log := &eventLog{file: io.Discard, clock: startClock(limit, stop)}
		for range 2 {
			line, err := core.MarshalEvent(core.ModelRetried{Attempt: 1, WaitMS: float64(wait.Milliseconds())})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := log.Write(append(line, '\n')); err != nil {
				t.Fatal(err)
			}
			time.Sleep(wait)
		}
		time.Sleep(limit - time.Second)
		synctest.Wait()
		if limited.Err() != nil {
			t.Error("the agent was stopped before it had used its time")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if limited.Err() == nil {
			t.Error("the agent goes on past its limit")
		}
	})
}
