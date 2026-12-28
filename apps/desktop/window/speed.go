package window

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	speedCurveCap  = curveTurns
	liveSpeedAfter = 150 * time.Millisecond
)

// speedPoint is the measured speed and timing of one Turn.
type speedPoint struct {
	turn       int
	rate       float64
	firstToken time.Duration
	output     uint64
}

// speedReading is the latest throughput and time to first token, both of one
// reply, estimated while it streams. Either is 0 while it is not known.
type speedReading struct {
	rate       float64
	firstToken time.Duration
	live       bool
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
	return speedReading{float64(contract.EstimateTokens(live.Bytes)) / d.Seconds(), live.FirstToken, true}, true
}

// speedNow is the reading of the reply that streams, once there is one, and else
// that of the last point of the curve.
func speedNow(live timeline.LiveSpeed, curve []speedPoint) speedReading {
	reading, streams := liveReading(live)
	if streams || len(curve) == 0 {
		return reading
	}
	last := curve[len(curve)-1]
	return speedReading{rate: last.rate, firstToken: last.firstToken}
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
	u.speedNow = ui.NewMemo(func() speedReading {
		now := speedNow(live.Get(), u.speedCurve.Get())
		if now.rate == 0 {
			// No reply has a speed that this time could be taken to belong to.
			now.firstToken = u.speed.Get().firstToken()
		}
		return now
	})
}

// number writes a reading the same way at every size, marked with a tilde while
// estimated, and nothing for one that is not known.
func (r speedReading) number() string {
	n := rateText(r.rate)
	if n != "" && r.live {
		return "~" + n
	}
	return n
}

// figure is number and its unit apart, or notKnown for a reading that is not
// known.
func (r speedReading) figure() (figure, unit string) {
	if n := r.number(); n != "" {
		return n, perSecond
	}
	return notKnown, ""
}

// words are number with its unit.
func (r speedReading) words() string {
	if n := r.number(); n != "" {
		return n + " " + perSecond
	}
	return ""
}

// knownSpeed writes a measured rate with its unit.
func knownSpeed(rate float64) string { return speedReading{rate: rate}.words() }
