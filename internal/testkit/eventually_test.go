package testkit_test

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// failures keeps what Eventually and Receive fail a test with.
type failures []string

func (*failures) Helper() {}

func (f *failures) Fatalf(format string, arguments ...any) {
	*f = append(*f, fmt.Sprintf(format, arguments...))
}

func TestEventuallyWaitsForWhatHappensLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var failed failures
		testkit.Eventually(&failed, "a late thing", func() bool { return time.Since(start) >= testkit.HangLimit-time.Second })
		if len(failed) != 0 {
			t.Fatalf("failed with %q", failed)
		}
	})
}

func TestEventuallyFailsAfterTheHangLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var failed failures
		testkit.Eventually(&failed, "the Run to end", func() bool { return false })
		if len(failed) != 1 || failed[0] != "waited 30s in vain for the Run to end" {
			t.Fatalf("failed with %q", failed)
		}
		if elapsed := time.Since(start); elapsed < testkit.HangLimit || elapsed > testkit.HangLimit+time.Second {
			t.Fatalf("gave up after %s", elapsed)
		}
	})
}

func TestReceiveReturnsAValueThatComesLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		from := make(chan int)
		go func() {
			time.Sleep(testkit.HangLimit - time.Second)
			from <- 7
		}()
		var failed failures
		if got := testkit.Receive(&failed, "a late value", from); got != 7 || len(failed) != 0 {
			t.Fatalf("got %d and failed with %q", got, failed)
		}
	})
}

func TestReceiveReturnsTheZeroValueAtTheEnd(t *testing.T) {
	from := make(chan int)
	close(from)
	var failed failures
	if got := testkit.Receive(&failed, "the end", from); got != 0 || len(failed) != 0 {
		t.Fatalf("got %d and failed with %q", got, failed)
	}
}

func TestReceiveFailsAfterTheHangLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var failed failures
		testkit.Receive(&failed, "the Run to end", make(chan struct{}))
		if len(failed) != 1 || failed[0] != "waited 30s in vain for the Run to end" {
			t.Fatalf("failed with %q", failed)
		}
		if elapsed := time.Since(start); elapsed != testkit.HangLimit {
			t.Fatalf("gave up after %s", elapsed)
		}
	})
}
