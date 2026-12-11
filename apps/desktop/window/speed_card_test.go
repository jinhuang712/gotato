package window

import (
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func TestSpeedCardSettlesWithoutPricingOrCache(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	r.app.setCard(CardPref{Name: cardSpeed, Place: placeComposer, Size: cardSmall})
	at := time.Unix(100, 0)
	head := func(after time.Duration) core.Header {
		return core.Header{SessionID: "s1", RunID: "run-1", Turn: 1, Number: cv.live.Peek().Head() + 1, Time: at.Add(after)}
	}
	r.feed(core.TurnStarted{Header: head(0)})
	r.feed(core.ReplyStarted{Header: head(0), MessageID: "reply"})
	r.feed(core.TextDelta{Header: head(2 * time.Second), MessageID: "reply", Text: strings.Repeat("a", 32)})
	if r.shows("Speed card") {
		t.Fatal("the first delta showed a speed card before any decode time")
	}
	r.feed(core.TextDelta{Header: head(2200 * time.Millisecond), MessageID: "reply", Text: strings.Repeat("b", 32)})
	if !r.shows("Speed card") || !r.shows("~80 tok/s") {
		t.Fatalf("the live card did not show ~80 tok/s: %q", r.tt.Texts())
	}
	message := models.AssistantMessage("Done.")
	message.ID, message.Usage.OutputTokens = "reply", 136
	r.feed(core.ReplyEnded{Header: head(4 * time.Second), Model: "unpriced", Message: message})
	if !r.shows("68 tok/s") || r.shows("~80 tok/s") || r.shows("Cost card") || r.shows("Cache card") {
		t.Fatalf("the finished reply did not show 68 tok/s independently: %q", r.tt.Texts())
	}
	r.feed(core.TurnEnded{Header: head(5 * time.Second), Usage: message.Usage})
	if got := r.app.usage.speed.Peek(); got.Live || got.Latest != 68 || got.TotalOutput != 136 || len(got.Curve) != 1 {
		t.Errorf("the ledger and ReplyEnded produced %+v, want a single settled point", got)
	}
}

func TestSpeedCardShowsItsCurveInBothPlaces(t *testing.T) {
	r := usageRig(t)
	for _, place := range cardPlaces {
		r.putCard(cardSpeed, place, cardLarge)
		chart, latest := r.mustFind("Speed curve"), r.mustFind("Latest")
		if place == placeSidebar && chart.Y+chart.H > latest.Y {
			t.Errorf("the sidebar chart %v should sit above Latest %v", chart, latest)
		}
		if place == placeComposer && chart.X+chart.W > latest.X {
			t.Errorf("the composer chart %v should sit left of Latest %v", chart, latest)
		}
	}
}

func TestSpeedTipNamesTheMeasuredTurn(t *testing.T) {
	curve := []speedPoint{{3, 68, 1200 * time.Millisecond, 136}, {4, 70, 0, 140}}
	if got := speedTip(curve, 0); got != "Turn 3 · 68 tok/s · TTFT 1.2s · 136 out" {
		t.Errorf("tooltip = %q", got)
	}
	if got := speedTip(curve, -1); got != "Turn 4 · 70 tok/s · TTFT — · 140 out" {
		t.Errorf("tooltip for last turn = %q", got)
	}
}

func TestSpeedCardDrawsNoFramesAtRest(t *testing.T) {
	c := newQuiet(t)
	c.clock = 61 * time.Minute
	c.moved()
	c.putCard(cardSpeed, placeSidebar, cardLarge)
	if n := c.tt.Timers(); n != 0 {
		t.Errorf("the idle window has %d timers, want zero", n)
	}
	if n := c.frames(3 * time.Hour); n != 0 {
		t.Errorf("the idle window drew %d frames, want zero", n)
	}
}
