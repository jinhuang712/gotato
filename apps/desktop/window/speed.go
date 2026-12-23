package window

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	speedCurveCap  = curveTurns
	liveSpeedAfter = 150 * time.Millisecond
)

// speedPoint is the measured speed and timing of one Turn.
type speedPoint struct {
	Turn         int
	TokensPerSec float64
	FirstToken   time.Duration
	Output       uint64
}

// speedReading is the latest throughput and time to first token, estimated
// while a reply streams. The zero value is that nothing was measured.
type speedReading struct {
	Latest     float64
	FirstToken time.Duration
	Live       bool
}

// liveReading estimates the speed of the reply that streams. It uses only time
// measured between deltas, so that a clock that advances without new text has no
// effect on it.
func liveReading(live timeline.LiveSpeed) (speedReading, bool) {
	d := live.LastAt.Sub(live.FirstAt)
	// [CONTRACT] wait for enough output and decode time to estimate a rate.
	if !live.Active || live.FirstAt.IsZero() || live.Bytes == 0 || d < liveSpeedAfter {
		return speedReading{}, false
	}
	return speedReading{float64(timeline.EstimateTokens(live.Bytes)) / d.Seconds(), live.FirstToken, true}, true
}

// speedNow is the reading of the reply that streams, once there is one, and else
// that of the last point of the curve.
func speedNow(live timeline.LiveSpeed, curve []speedPoint) speedReading {
	reading, streams := liveReading(live)
	if streams || len(curve) == 0 {
		return reading
	}
	last := curve[len(curve)-1]
	return speedReading{Latest: last.TokensPerSec, FirstToken: last.FirstToken}
}

// followSpeed follows the replies apart from the live estimate, so that a delta
// does not read them again.
func (u *usage) followSpeed() {
	u.speed = ui.NewMemo(func() *speedSeries { return speedSeriesOf(u.answered.Get()) })
	u.speedWhole = ui.NewMemo(func() *speedShown { return u.speed.Get().within(speedWindow{}) })
	u.speedCurve = ui.NewMemoFunc(func() []speedPoint { return u.speed.Get().curve() }, slices.Equal[[]speedPoint])
	live := ui.NewMemo(func() timeline.LiveSpeed {
		if cv := u.conv(); cv != nil {
			return cv.state().LiveSpeed()
		}
		return timeline.LiveSpeed{}
	})
	u.speedNow = ui.NewMemo(func() speedReading { return speedNow(live.Get(), u.speedCurve.Get()) })
}

// speedText writes a rate with its unit, marked with a tilde while estimated.
func speedText(r speedReading) string { return speedNumber(r) + " tok/s" }

// speedNumber writes a rate the same way at every size: a count of tokens, as
// thousands writes them (82, 4.1k, 38k, 1.2M), marked with a tilde while
// estimated.
func speedNumber(r speedReading) string {
	n := thousands(int(math.Round(r.Latest)))
	if r.Live {
		return "~" + n
	}
	return n
}

// knownSpeed writes a measured rate with its unit, and nothing for one that is
// not known.
func knownSpeed(rate float64) string {
	if n := usageSpeed(rate); n != "" {
		return n + " tok/s"
	}
	return ""
}

// usageSpeed is knownSpeed without the unit, which stands at the head of the
// usage table.
func usageSpeed(rate float64) string {
	if math.IsNaN(rate) || rate <= 0 {
		return ""
	}
	return speedNumber(speedReading{Latest: rate})
}
