package window

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// speedTurn is the ledger's row of a reply that started after seconds.
func speedTurn(number int, after, elapsed, first float64, output uint64) timeline.TurnUsage {
	of := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	return timeline.TurnUsage{Number: number, StartedAt: speedStart.Add(of(after)), FirstToken: of(first), ReplyElapsed: of(elapsed), Usage: models.Usage{OutputTokens: output}}
}

func recordSeries(t *testing.T) *speedSeries {
	t.Helper()
	_, cv := usageAppWith(t, speedEvents(speedRecord))
	return speedSeriesOf(cv.state().Requests())
}

func near(got, want float64) bool { return math.Abs(got-want) < 0.005 }

// The figures of the whole record are those the prototype shows.
func TestSpeedFiguresOfTheRecord(t *testing.T) {
	shown := recordSeries(t).within(speedWindow{})
	if n, gaps := len(shown.replies()), len(shown.pauses()); n != 67 || gaps != 12 {
		t.Fatalf("%d replies and %d gaps, want 67 and 12", n, gaps)
	}
	if got := metricText(speedRate, shown.average[speedRate]); got != "139.8" {
		t.Errorf("average speed %s", got)
	}
	if got := metricText(speedRate, shown.median[speedRate]); got != "146.0" {
		t.Errorf("median speed %s", got)
	}
	if got := metricText(speedDelay, shown.average[speedDelay]); got != "1.32" {
		t.Errorf("average first token %s", got)
	}
	if got := metricText(speedDelay, shown.median[speedDelay]); got != "1.30" {
		t.Errorf("median first token %s", got)
	}
	if got := metricText(speedRate, shown.peak); got != "198.1" || shown.output != 52927 || gapText(shown.paused) != "8m 04s" {
		t.Errorf("peak %s, output %d, gaps %s", got, shown.output, gapText(shown.paused))
	}
}

// The average speed is all output over all generation time, and the others give
// each reply one weight. A reply with no first token counts for the speed alone.
func TestSpeedAveragesAndMedians(t *testing.T) {
	shown := speedSeriesOf([]timeline.TurnUsage{
		speedTurn(1, 0, 2, 1, 100), speedTurn(2, 10, 5, 2, 30), speedTurn(3, 20, 6, 0, 300), speedTurn(4, 30, 5, 1, 80),
	}).within(speedWindow{})
	if got := shown.average[speedRate]; !near(got, 510.0/14) {
		t.Errorf("average speed %v", got)
	}
	if got := shown.median[speedRate]; !near(got, 35) {
		t.Errorf("median of 100, 10, 50 and 20 is %v", got)
	}
	if got := shown.average[speedDelay]; !near(got, 4.0/3) || shown.median[speedDelay] != 1 {
		t.Errorf("first token average %v, median %v", got, shown.median[speedDelay])
	}
	if !math.IsNaN(shown.replies()[2].value[speedDelay]) || !near(shown.replies()[2].value[speedRate], 50) {
		t.Errorf("the reply with no first token reads %v", shown.replies()[2].value)
	}
}

func TestMedianOfNothingIsNotKnown(t *testing.T) {
	if got := medianOf(nil); !math.IsNaN(got) {
		t.Errorf("median of nothing = %v", got)
	}
}

// A gap runs from the end of a reply to the start of the next one, whether the
// ledger has a row for the compaction, a mark on the Turn, or a mark on a Turn
// that gave no reply. A pause with no compaction is no gap.
func TestSpeedGaps(t *testing.T) {
	marked, failed := speedTurn(3, 30, 5, 1, 50), speedTurn(4, 40, 0, 0, 0)
	marked.Compacted, failed.Compacted = true, true
	first := speedTurn(1, 0, 5, 1, 50)
	first.Compacted = true
	series := speedSeriesOf([]timeline.TurnUsage{
		first, {Usage: models.Usage{OutputTokens: 900}}, speedTurn(2, 12, 5, 1, 50), marked, failed, speedTurn(5, 50, 5, 1, 50), speedTurn(6, 90, 5, 1, 50),
	})
	at := func(s int) time.Time { return speedStart.Add(time.Duration(s) * time.Second) }
	want := []speedGap{{at(5), at(12), 1}, {at(17), at(30), 2}, {at(35), at(50), 3}}
	if !slices.Equal(series.gaps, want) {
		t.Errorf("gaps %v, want %v", series.gaps, want)
	}
	if len(series.samples) != 5 {
		t.Errorf("%d samples, want the 5 replies that ended", len(series.samples))
	}
}

// A compaction that failed is no gap, since the conversation went on as it was.
func TestAFailedCompactionIsNoGap(t *testing.T) {
	series := speedSeriesOf([]timeline.TurnUsage{speedTurn(1, 0, 5, 1, 50), failedCompaction, speedTurn(2, 12, 5, 1, 50)})
	if len(series.gaps) != 0 || len(series.samples) != 2 {
		t.Errorf("%d gaps between %d samples, want 2 samples with none", len(series.gaps), len(series.samples))
	}
}

// A reply in flight is no point of the curves until it ends.
func TestSpeedSeriesLeavesOutAReplyInFlight(t *testing.T) {
	open := timeline.TurnUsage{Number: 2, StartedAt: speedStart.Add(time.Minute), FirstToken: time.Second}
	series := speedSeriesOf([]timeline.TurnUsage{speedTurn(1, 0, 5, 1, 50), open})
	if len(series.samples) != 1 || !series.timed {
		t.Errorf("%d samples, timed %v", len(series.samples), series.timed)
	}
}

// One reply without a start time leaves the whole conversation without a time
// axis and without a window.
func TestSpeedSeriesWithoutTimes(t *testing.T) {
	old := speedTurn(1, 0, 5, 1, 50)
	old.StartedAt = time.Time{}
	compacted := speedTurn(2, 60, 5, 1, 50)
	compacted.Compacted = true
	series := speedSeriesOf([]timeline.TurnUsage{old, compacted})
	if series.timed {
		t.Fatal("the series has a time axis")
	}
	shown := series.within(speedWindow{last: time.Minute})
	if len(shown.replies()) != 2 || len(shown.pauses()) != 1 || shown.paused != 0 {
		t.Errorf("%d replies, %d gaps of %v, want the whole session", len(shown.replies()), len(shown.pauses()), shown.paused)
	}
}

// A clock that was set back leaves the conversation without a time axis.
func TestSpeedSeriesWithTimesThatRunBack(t *testing.T) {
	if speedSeriesOf([]timeline.TurnUsage{speedTurn(1, 100, 5, 1, 50), speedTurn(2, 40, 5, 1, 50)}).timed {
		t.Error("the series has a time axis")
	}
}
