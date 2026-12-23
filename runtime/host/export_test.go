package host

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/runtime/host/internal/clock"
)

// SetBeforeDetach sets the hook that holds a Run after it has settled and
// before its live Session stops taking messages.
func (r *Runner) SetBeforeDetach(fn func()) { r.hooks.beforeDetach = fn }

// SetBeforeRelease sets the hook that holds a Run after it has stopped taking
// messages and before it releases its Session.
func (r *Runner) SetBeforeRelease(fn func()) { r.hooks.beforeRelease = fn }

// SetBeforePause sets the hook that runs when PauseSession or ResumeSession is
// about to change a pause, before the last look at whether the Runner is open.
func (r *Runner) SetBeforePause(fn func()) { r.hooks.beforePause = fn }

// SetClosing sets the hook that holds Close once the Runner is closed and before
// it looks for paused Runs.
func (r *Runner) SetClosing(fn func()) { r.hooks.closing = fn }

// Clock and Timer are the time a Runner waits by, which a test advances itself.
type (
	Clock = clock.Clock
	Timer = clock.Timer
)

// WithClock returns cfg with its warm Sessions timed by c, so no test waits
// for a TTL.
func WithClock(cfg Config, c Clock) Config {
	cfg.clock = c
	return cfg
}

// SetOnSendRetry sets the hook that counts the rounds of Send's loop.
func (r *Runner) SetOnSendRetry(fn func()) { r.hooks.onSendRetry = fn }

// SetDrainStopWait sets how long Drain waits for the Runs it stopped.
func (r *Runner) SetDrainStopWait(d time.Duration) { r.hooks.drainStop = d }

// WarmLimit returns the bound on warm Sessions in force.
func (r *Runner) WarmLimit() int { return r.bounds.MaxWarmSessions }

// MarkUnreleased and RepairReleases expose the repair of release writes to a
// test, which drives a pass itself instead of waiting for a tick.
func (r *Runner) MarkUnreleased(id string) { r.releases.mark(id) }

// RepairReleases runs one repair pass.
func (r *Runner) RepairReleases() { r.retryReleases(context.Background()) }
