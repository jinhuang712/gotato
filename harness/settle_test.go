package harness

import (
	"sync/atomic"
	"testing"
)

// A Session that waits for its last holder has one retry, which Close waits
// for; the wait ends with the Session settled or not, and may start again.
func TestSettlerRunsOneRetryForEachWaitingSession(t *testing.T) {
	t.Parallel()
	s := newSettler()
	var runs atomic.Int32
	release := make(chan struct{})
	retry := func(id string, finish func(string)) func() {
		return func() {
			runs.Add(1)
			<-release
			finish(id)
		}
	}
	s.startWait("a", retry("a", s.finishWait))
	s.startWait("a", retry("a", s.finishWait))
	s.startWait("b", retry("b", s.stopWait))
	if s.isSettled("a") {
		t.Error("a Session that waits counts as settled")
	}
	close(release)
	s.waitBackground()
	if got := runs.Load(); got != 2 {
		t.Errorf("%d retries ran, want one for each of the 2 Sessions", got)
	}
	if !s.isSettled("a") || s.isSettled("b") {
		t.Errorf("settled: a %v, b %v, want a alone", s.isSettled("a"), s.isSettled("b"))
	}
	s.startWait("b", retry("b", s.finishWait))
	s.waitBackground()
	if got := runs.Load(); got != 3 || !s.isSettled("b") {
		t.Errorf("after another wait: %d retries, b settled %v, want 3 and true", got, s.isSettled("b"))
	}
}

// unsettle has only the Session it names settled again.
func TestSettlerForgetsASettledSession(t *testing.T) {
	t.Parallel()
	s := newSettler()
	s.markSettled("a")
	s.markSettled("b")
	s.unsettle("a")
	if s.isSettled("a") || !s.isSettled("b") {
		t.Errorf("settled: a %v, b %v, want b alone", s.isSettled("a"), s.isSettled("b"))
	}
}
