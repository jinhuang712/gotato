package window

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

const (
	speedCurveCap  = curveTurns
	liveSpeedAfter = 150 * time.Millisecond
	bytesPerToken  = 4
)

// speedPoint is the measured speed and timing of one Turn.
type speedPoint struct {
	Turn         int
	TokensPerSec float64
	FirstToken   time.Duration
	Output       uint64
}

// speedReading is the latest throughput and time to first token, estimated
// while a reply streams.
type speedReading struct {
	Latest     float64
	FirstToken time.Duration
	Live       bool
}

// speedSummary describes the model's replies, with a curve of recent Turns.
type speedSummary struct {
	speedReading
	Curve         []speedPoint
	Average, Peak float64
	AvgFirstToken time.Duration
	TotalOutput   uint64
}

// speedOf describes the conversation's Turns, independently of prices and
// caching. Compaction requests belong to the usage table alone.
func speedOf(requests []timeline.TurnUsage, live timeline.LiveSpeed) (speedSummary, bool) {
	sum, timed := measuredSpeed(requests)
	for _, t := range timed[max(len(timed)-speedCurveCap, 0):] {
		rate, _ := timeline.Speed(t)
		sum.Curve = append(sum.Curve, speedPoint{t.Number, rate, t.FirstToken, t.Usage.OutputTokens})
	}
	if len(sum.Curve) > 0 {
		last := sum.Curve[len(sum.Curve)-1]
		sum.speedReading = speedReading{Latest: last.TokensPerSec, FirstToken: last.FirstToken}
	}
	return withLiveSpeed(sum, live)
}

func measuredSpeed(requests []timeline.TurnUsage) (speedSummary, []timeline.TurnUsage) {
	var sum speedSummary
	var timed []timeline.TurnUsage
	var first time.Duration
	var heard int
	for _, t := range requests {
		if t.Number <= 0 {
			continue
		}
		sum.TotalOutput += t.Usage.OutputTokens
		if t.FirstToken > 0 {
			first += t.FirstToken
			heard++
		}
		if rate, ok := timeline.Speed(t); ok {
			timed = append(timed, t)
			sum.Peak = max(sum.Peak, rate)
		}
	}
	if heard > 0 {
		sum.AvgFirstToken = first / time.Duration(heard)
	}
	sum.Average, _ = timeline.AverageSpeed(timed)
	return sum, timed
}

// withLiveSpeed uses only time measured between deltas. A clock that advances
// without new text has no effect on the estimate.
func withLiveSpeed(sum speedSummary, live timeline.LiveSpeed) (speedSummary, bool) {
	d := live.LastAt.Sub(live.FirstAt)
	// [CONTRACT] wait for enough output and decode time to estimate a rate.
	if live.Active && !live.FirstAt.IsZero() && live.Bytes > 0 && d >= liveSpeedAfter {
		tokens := max(live.Bytes/bytesPerToken, 1)
		sum.speedReading = speedReading{float64(tokens) / d.Seconds(), live.FirstToken, true}
	}
	return sum, len(sum.Curve) > 0 || sum.Live
}

// replyOutput holds the count at ReplyEnded until the ledger reports it in
// TurnEnded, which can follow tool execution.
type replyOutput struct {
	run    models.RunID
	turn   models.TurnNumber
	tokens uint64
}

// withReplyOutput supplies the count only to the Speed card's own input.
func withReplyOutput(requests []timeline.TurnUsage, reply replyOutput) []timeline.TurnUsage {
	if len(requests) == 0 || reply.tokens == 0 {
		return requests
	}
	i := len(requests) - 1
	last := requests[i]
	if last.Number <= 0 || last.Run != reply.run || last.Turn != reply.turn || last.Usage.OutputTokens != 0 {
		return requests
	}
	last.Usage.OutputTokens = reply.tokens
	requests = slices.Clone(requests)
	requests[i] = last
	return requests
}

// followSpeed tracks measurements separately from the live estimate so a
// delta does not recompute the historical curve.
func (a *App) followSpeed() {
	u := &a.usage
	reply := ui.NewMemo(func() replyOutput {
		if cv := a.conv(); cv != nil {
			cv.state()
			return cv.replyOutput
		}
		return replyOutput{}
	})
	u.replies = ui.NewMemoFunc(func() []timeline.TurnUsage {
		return withReplyOutput(u.requests.Get(), reply.Get())
	}, slices.Equal[[]timeline.TurnUsage])
	settled := ui.NewMemoFunc(func() *speedSummary {
		sum, _ := speedOf(u.replies.Get(), timeline.LiveSpeed{})
		return &sum
	}, samePtr[speedSummary])
	live := ui.NewMemo(func() timeline.LiveSpeed {
		if cv := a.conv(); cv != nil {
			return cv.state().LiveSpeed()
		}
		return timeline.LiveSpeed{}
	})
	u.speed = ui.NewMemoFunc(func() *speedSummary {
		if sum, ok := withLiveSpeed(*settled.Get(), live.Get()); ok {
			return &sum
		}
		return nil
	}, samePtr[speedSummary])
	u.speedCurve = ui.NewMemoFunc(func() []speedPoint { return settled.Get().Curve }, slices.Equal[[]speedPoint])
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
