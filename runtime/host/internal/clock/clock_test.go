package clock_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
	"github.com/jinhuang712/gotato/runtime/host/internal/clock/clocktest"
)

func TestEveryCallsAtItsInterval(t *testing.T) {
	c := clocktest.New(time.Unix(0, 0))
	calls := 0
	ticker := clock.Every(c, 10*time.Second, func() { calls++ })
	c.Advance(35 * time.Second)
	if calls != 3 {
		t.Fatalf("%d calls in 35s at every 10s, want 3", calls)
	}
	ticker.Stop()
	c.Advance(time.Minute)
	if calls != 3 {
		t.Fatalf("%d calls after Stop, want 3", calls)
	}
	ticker.Stop() // twice is a no-op
}

func TestStopWaitsForTheCallThatIsRunning(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var finished bool
	ticker := clock.Every(clock.System(), time.Millisecond, func() {
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		finished = true
	})
	<-started
	stopped := make(chan struct{})
	go func() { ticker.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a call was running")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	<-stopped
	if !finished {
		t.Fatal("Stop returned before the call ended")
	}
}

func TestSleepEndsWithTheClockOrTheContext(t *testing.T) {
	c := clocktest.New(time.Unix(0, 0))
	done := make(chan error, 1)
	go func() { done <- clock.Sleep(context.Background(), c, time.Minute) }()
	testkit.Eventually(t, "the sleeper to set its timer", func() bool { return c.Timers() > 0 })
	c.Advance(time.Minute)
	if err := <-done; err != nil {
		t.Fatalf("Sleep = %v after the clock reached it", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := clock.Sleep(ctx, c, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("Sleep on a canceled ctx = %v", err)
	}
}

func TestSinceReadsTheClock(t *testing.T) {
	c := clocktest.New(time.Unix(100, 0))
	start := c.Now()
	c.Advance(90 * time.Second)
	if got := clock.Since(c, start); got != 90*time.Second {
		t.Fatalf("Since = %v, want 90s", got)
	}
}
