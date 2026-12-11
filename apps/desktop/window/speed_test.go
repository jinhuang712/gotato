package window

import (
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

func TestSpeedOfKeepsRecentTimedTurns(t *testing.T) {
	requests := []timeline.TurnUsage{
		{Number: 1, FirstToken: time.Second, ReplyElapsed: 2 * time.Second, Usage: models.Usage{OutputTokens: 120}},
		{ReplyElapsed: time.Second, Usage: models.Usage{OutputTokens: 1000}},
	}
	for n := 2; n <= speedCurveCap+1; n++ {
		requests = append(requests, timeline.TurnUsage{Number: n, FirstToken: 2 * time.Second, ReplyElapsed: 4 * time.Second, Usage: models.Usage{OutputTokens: 136}})
	}
	requests = append(requests, timeline.TurnUsage{Number: speedCurveCap + 2, Usage: models.Usage{OutputTokens: 11}})
	sum, ok := speedOf(requests, timeline.LiveSpeed{})
	if !ok || len(sum.Curve) != speedCurveCap {
		t.Fatalf("speedOf returned ok=%v, curve has %d points, want %d", ok, len(sum.Curve), speedCurveCap)
	}
	if first, last := sum.Curve[0], sum.Curve[speedCurveCap-1]; first.Turn != 2 || last != (speedPoint{speedCurveCap + 1, 68, 2 * time.Second, 136}) {
		t.Errorf("curve starts at %+v and ends at %+v", first, last)
	}
	got := sum.speedReading
	if want := (speedReading{68, 2 * time.Second, false}); got != want {
		t.Errorf("latest = %+v, want %+v", got, want)
	}
	wantAvg := float64(120+speedCurveCap*136) / (1 + 2*speedCurveCap)
	if math.Abs(sum.Average-wantAvg) > 1e-9 || sum.Peak != 120 || sum.TotalOutput != 120+speedCurveCap*136+11 || sum.AvgFirstToken != 1960*time.Millisecond {
		t.Errorf("speedOf summary = %+v, want weighted average %v and all actual Turns counted", sum, wantAvg)
	}
}

func TestSpeedOfWaitsForLiveDeltas(t *testing.T) {
	at := time.Unix(100, 0)
	live := timeline.LiveSpeed{Active: true, FirstAt: at, LastAt: at.Add(149 * time.Millisecond), FirstToken: time.Second, Bytes: 432}
	if sum, ok := speedOf(nil, live); ok {
		t.Errorf("speedOf showed a premature estimate: %+v", sum)
	}
	live.LastAt = at.Add(150 * time.Millisecond)
	sum, ok := speedOf(nil, live)
	if !ok || sum.speedReading != (speedReading{720, time.Second, true}) || len(sum.Curve) != 0 {
		t.Errorf("speedOf live = %+v, %t, want ~720 tok/s and no settled points", sum, ok)
	}
	live.LastAt = at.Add(time.Second)
	live.Bytes = 1
	if sum, ok := speedOf(nil, live); !ok || sum.Latest != 1 {
		t.Errorf("speedOf one byte = %+v, %t, want ~1 tok/s", sum, ok)
	}
}

func TestLiveSpeedKeepsTheLastMeasuredRateUntilReady(t *testing.T) {
	requests := []timeline.TurnUsage{{Number: 1, ReplyElapsed: time.Second, Usage: models.Usage{OutputTokens: 68}}}
	sum, ok := speedOf(requests, timeline.LiveSpeed{Active: true})
	if !ok || sum.Live || sum.Latest != 68 {
		t.Errorf("speedOf waiting for first token = %+v, %t, want 68 tok/s", sum, ok)
	}
}
