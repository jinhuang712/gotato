package window

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func TestSpeedCardSettlesWithoutPricingOrCache(t *testing.T) {
	r := newRig(t)
	cv := r.running()
	r.app.cards.setCard(CardPref{Name: cardSpeed, Place: placeComposer, Size: cardSmall})
	at := time.Unix(100, 0)
	head := func(after time.Duration) core.Header {
		return core.Header{SessionID: "s1", RunID: "run-1", Turn: 1, Number: cv.live.Peek().Head() + 1, Time: at.Add(after)}
	}
	r.feed(core.TurnStarted{Header: head(0)})
	r.feed(core.ReplyStarted{Header: head(0), MessageID: "reply"})
	r.feed(core.TextDelta{Header: head(2 * time.Second), MessageID: "reply", Text: strings.Repeat("a", 32)})
	card := &cardRig{t, r.app, r.tt}
	if !r.shows("Speed card") || !card.shows(notKnown) || r.shows("tok/s") {
		t.Fatalf("the first delta showed a speed before any decode time: %q", r.tt.Texts())
	}
	r.feed(core.TextDelta{Header: head(2200 * time.Millisecond), MessageID: "reply", Text: strings.Repeat("b", 32)})
	if !r.shows("Speed card") || !r.shows("~80 tok/s") {
		t.Fatalf("the live card did not show ~80 tok/s: %q", r.tt.Texts())
	}
	message := models.AssistantMessage("Done.")
	message.ID, message.Usage.OutputTokens = "reply", 136
	r.feed(core.ReplyEnded{Header: head(4 * time.Second), Model: "unpriced", Message: message})
	if !r.shows("68 tok/s") || r.shows("~80 tok/s") || r.shows("Cost card") || card.shows(notKnown) {
		t.Fatalf("the finished reply did not show 68 tok/s independently: %q", r.tt.Texts())
	}
	r.feed(core.TurnEnded{Header: head(5 * time.Second), Usage: message.Usage})
	now, whole, curve := r.app.usage.speedNow.Peek(), r.app.usage.speedWhole.Peek(), r.app.usage.speedCurve.Peek()
	if now.live || now.rate != 68 || whole.output != 136 || len(curve) != 1 {
		t.Errorf("the ledger gives %+v, output %d and %+v, want a single settled point", now, whole.output, curve)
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
	if got := speedTip(curve, 0).String(); got != "Reply 3\nSpeed 68 tok/s\nFirst token 1.2s\nOutput 136" {
		t.Errorf("tooltip = %q", got)
	}
	if got := speedTip(curve, -1).String(); got != "Reply 4\nSpeed 70 tok/s\nOutput 140" {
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

// A rate is written the same way in the small card, the larger ones, the chip
// over the composer and the usage table.
func TestARateIsWrittenTheSameWayAtEverySize(t *testing.T) {
	for _, c := range []struct {
		rate         float64
		live         bool
		number, unit string
	}{
		{82.4, false, "82", "82 tok/s"},
		{82.4, true, "~82", "~82 tok/s"},
		{4120, false, "4.1k", "4.1k tok/s"},
		{38000, false, "38k", "38k tok/s"},
		{141242938, false, "141.2M", "141.2M tok/s"},
	} {
		r := speedReading{rate: c.rate, live: c.live}
		if got := r.number(); got != c.number {
			t.Errorf("number(%v) = %q, want %q", c.rate, got, c.number)
		}
		if got := r.words(); got != c.unit {
			t.Errorf("words(%v) = %q, want %q", c.rate, got, c.unit)
		}
		if got := knownSpeed(c.rate); !c.live && got != c.unit {
			t.Errorf("knownSpeed(%v) = %q, want %q", c.rate, got, c.unit)
		}
		if got := rateText(c.rate); !c.live && got != c.number {
			t.Errorf("rateText(%v) = %q, want %q", c.rate, got, c.number)
		}
	}
}

// The figure of a small card is never cut: the unit gives way before it.
func TestASmallCardFigureKeepsItsRoom(t *testing.T) {
	style := s.Of(s.FontSize(sizeCardFigure), s.FontWeight(weightMedium), s.LetterSpacing(trackFigure), s.FontFeatures("tnum"))
	if !figureFits("141", "tok/s", style) {
		t.Error("a rate of three digits and its unit do not fit a small card")
	}
	if figureFits("141.2M", "tok/s", style) {
		t.Error("141.2M and its unit fit a small card, which the unit's rule leaves out")
	}
	if !figureFits("141.2M", "", style) {
		t.Error("141.2M alone does not fit a small card")
	}
}

// The Speed column of the usage table holds the widest rate a model gives, so
// that no rate in it is cut.
func TestTheUsageSpeedColumnHoldsARate(t *testing.T) {
	const speedColumn = 6
	for _, rate := range []float64{999, 4120, 38000, 999999, 1.2e6} {
		if wide := textWidth(rateText(rate), sizeUI); wide > regularUsage.widths[speedColumn] {
			t.Errorf("%q is %v points wide, the column %v", rateText(rate), wide, regularUsage.widths[speedColumn])
		}
	}
}
