package window

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestTheSpeedCurveKeepsRecentTimedTurns(t *testing.T) {
	requests := []timeline.TurnUsage{
		{Number: 1, FirstToken: time.Second, ReplyElapsed: 2 * time.Second, Usage: models.Usage{OutputTokens: 120}},
		{ReplyElapsed: time.Second, Usage: models.Usage{OutputTokens: 1000}},
	}
	for n := 2; n <= speedCurveCap+1; n++ {
		requests = append(requests, timeline.TurnUsage{Number: n, FirstToken: 2 * time.Second, ReplyElapsed: 4 * time.Second, Usage: models.Usage{OutputTokens: 136}})
	}
	requests = append(requests, timeline.TurnUsage{Number: speedCurveCap + 2, Usage: models.Usage{OutputTokens: 11}})
	series := speedSeriesOf(requests)
	curve := series.curve()
	if len(curve) != speedCurveCap {
		t.Fatalf("the curve has %d points, want %d", len(curve), speedCurveCap)
	}
	if first, last := curve[0], curve[speedCurveCap-1]; first.Turn != 2 || last != (speedPoint{speedCurveCap + 1, 68, 2 * time.Second, 136}) {
		t.Errorf("curve starts at %+v and ends at %+v", first, last)
	}
	got := speedNow(timeline.LiveSpeed{}, curve)
	if want := (speedReading{68, 2 * time.Second, false}); got != want {
		t.Errorf("latest = %+v, want %+v", got, want)
	}
	wantAvg := float64(120+speedCurveCap*136) / (1 + 2*speedCurveCap)
	whole := series.within(speedWindow{}).speedFigures
	if math.Abs(whole.average[speedRate]-wantAvg) > 1e-9 || whole.peak != 120 || whole.output != 120+speedCurveCap*136+11 || math.Abs(whole.average[speedDelay]-1.96) > 1e-9 {
		t.Errorf("the figures are %+v, want weighted average %v and all actual Turns counted", whole, wantAvg)
	}
}

func TestTheLiveSpeedWaitsForDeltas(t *testing.T) {
	at := time.Unix(100, 0)
	live := timeline.LiveSpeed{Active: true, FirstAt: at, LastAt: at.Add(149 * time.Millisecond), FirstToken: time.Second, Bytes: 432}
	if got, ok := liveReading(live); ok {
		t.Errorf("a premature estimate: %+v", got)
	}
	live.LastAt = at.Add(150 * time.Millisecond)
	if got := speedNow(live, nil); got != (speedReading{720, time.Second, true}) {
		t.Errorf("the live reading is %+v, want ~720 tok/s", got)
	}
	live.LastAt = at.Add(time.Second)
	live.Bytes = 1
	if got := speedNow(live, nil); got.Latest != 1 {
		t.Errorf("one byte reads %+v, want ~1 tok/s", got)
	}
}

func TestLiveSpeedKeepsTheLastMeasuredRateUntilReady(t *testing.T) {
	requests := []timeline.TurnUsage{{Number: 1, ReplyElapsed: time.Second, Usage: models.Usage{OutputTokens: 68}}}
	if got := speedNow(timeline.LiveSpeed{Active: true}, speedSeriesOf(requests).curve()); got.Live || got.Latest != 68 {
		t.Errorf("while the first token is awaited the reading is %+v, want 68 tok/s", got)
	}
}

// A reply that was stopped is no reply, so its first token counts neither in the
// average of the card nor in that of the Speed view.
func TestAStoppedReplyHasNoPartInTheAverages(t *testing.T) {
	head := func(number uint64, turn models.TurnNumber, at time.Duration) core.Header {
		return core.Header{SessionID: "s1", RunID: "run-1", Turn: turn, Number: number, Time: speedStart.Add(at)}
	}
	done := models.AssistantMessage("Done.")
	done.ID, done.Usage.OutputTokens = "a1", 100
	a, _ := usageAppWith(t, []core.Event{
		core.RunStarted{Header: head(1, 0, 0)},
		core.TurnStarted{Header: head(2, 1, 0)}, core.ReplyStarted{Header: head(3, 1, 0), MessageID: "a1"},
		core.TextDelta{Header: head(0, 1, time.Second), MessageID: "a1", Text: "Done."},
		core.ReplyEnded{Header: head(4, 1, 3*time.Second), Message: done}, core.TurnEnded{Header: head(5, 1, 3*time.Second), Usage: done.Usage},
		core.TurnStarted{Header: head(6, 2, 4*time.Second)}, core.ReplyStarted{Header: head(7, 2, 4*time.Second), MessageID: "a2"},
		core.TextDelta{Header: head(0, 2, 9*time.Second), MessageID: "a2", Text: "Well"},
		core.ReplyCutOff{Header: head(8, 2, 10*time.Second), Message: models.AssistantMessage("Well")},
		core.RunEnded{Header: head(9, 0, 10*time.Second), Status: core.RunStatusCanceled},
	})
	r := rigOf(t, a)
	r.putCard(cardSpeed, placeSidebar, cardLarge)
	if texts := r.cardTexts("Speed card"); !slices.Contains(texts, "1.0s") || slices.Contains(texts, "3.0s") {
		t.Errorf("the card says %q, want an average first token of 1.0s", texts)
	}
}
