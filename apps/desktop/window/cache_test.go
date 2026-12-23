package window

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// start is when the first request of the cache tests started.
var start = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

// turnSpec is Turn number of model, started minutes after start, that sent
// input tokens of which read were read from the cache and write written to it.
type turnSpec struct {
	number             int
	model              string
	minutes            float64
	input, read, write uint64
}

// cachedTurn is the Turn a spec describes.
func cachedTurn(s turnSpec) timeline.TurnUsage {
	return timeline.TurnUsage{
		Number: s.number, Model: s.model, StartedAt: start.Add(time.Duration(s.minutes * float64(time.Minute))),
		Usage: models.Usage{InputTokens: s.input, CacheReadTokens: s.read, CacheWriteTokens: s.write, OutputTokens: 10},
	}
}

// withSetup says a Turn's request holds setup tokens of instruction and Tool
// definitions.
func withSetup(t timeline.TurnUsage, setup int) timeline.TurnUsage {
	t.Request = &timeline.RequestTokens{Total: 2 * setup, Setup: setup}
	return t
}

// failedCompaction is the request of a compaction that failed after the model
// answered it, which left the conversation as it was.
var failedCompaction = timeline.TurnUsage{Model: "p/alpha", StartedAt: start.Add(11 * time.Minute), Failed: true, Usage: models.Usage{InputTokens: 9000, CacheReadTokens: 9000}}

// A provider that reports no cache has no card.
func TestCacheIsNothingWhileNoRequestUsedTheCache(t *testing.T) {
	a := costApp()
	for name, requests := range map[string][]timeline.TurnUsage{
		"none":      nil,
		"no cache":  {cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 1000}), cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 1200})},
		"in flight": {{Number: 1}},
	} {
		if got, ok := a.usage.cacheOf(cacheFacts{Requests: requests, Now: start}); ok {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The three kinds add up to the input, with the cache read of the title's
// rate; the curve holds the last 24 Turns that used input, oldest first, and
// leaves out the request of a compaction.
func TestCacheKindsAndCurve(t *testing.T) {
	a := costApp()
	var requests []timeline.TurnUsage
	for n := 1; n <= 30; n++ {
		requests = append(requests, cachedTurn(turnSpec{number: n, model: "p/alpha", minutes: float64(n), input: 1000, read: uint64(n * 10), write: 100}))
	}
	requests = slices.Insert(requests, 20, timeline.TurnUsage{Model: "p/alpha", Usage: models.Usage{InputTokens: 5000, CacheReadTokens: 4000}})
	got, ok := a.usage.cacheOf(cacheFacts{Requests: requests, Now: start})
	if !ok {
		t.Fatal("no cache")
	}
	total := timeline.Sum(requests)
	if want := timeline.CacheRate(total); got.Rate != want {
		t.Errorf("rate = %v, want %v", got.Rate, want)
	}
	read, write, fresh := total.CacheReadTokens, total.CacheWriteTokens, total.InputTokens-total.CacheReadTokens-total.CacheWriteTokens
	for i, want := range []uint64{read, write, fresh} {
		if got.Kinds[i].Tokens != want || math.Abs(got.Kinds[i].Share-float64(want)/float64(total.InputTokens)) > 1e-12 {
			t.Errorf("kind %d = %+v, want %d tokens", i, got.Kinds[i], want)
		}
	}
	if got.Kinds[0].Name != "Cache hit" || got.Kinds[1].Name != "Cache write" || got.Kinds[2].Name != "Not cached" {
		t.Errorf("kinds = %+v", got.Kinds)
	}
	if len(got.Curve) != 24 {
		t.Fatalf("curve holds %d Turns, want 24", len(got.Curve))
	}
	if first, last := got.Curve[0], got.Curve[23]; first.Read != 0.07 || last.Read != 0.3 || last.Write != 0.1 || math.Abs(last.Fresh-0.6) > 1e-12 {
		t.Errorf("curve runs from %+v to %+v, want Turn 7 to Turn 30", first, last)
	}
}

// A Turn missed when it read less than half of what it could have read: what
// the Turn before it cached, as far as its own input goes.
func TestCacheMisses(t *testing.T) {
	a := costApp()
	first := cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 10000, write: 10000})
	grown := cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 12000, read: 10000, write: 2000})
	for _, c := range []struct {
		name  string
		turns []timeline.TurnUsage
		want  int
	}{
		{"the first Turn", []timeline.TurnUsage{first}, 0},
		{"read as expected", []timeline.TurnUsage{first, grown, cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 13000, read: 12000, write: 1000})}, 0},
		{"read nothing", []timeline.TurnUsage{first, grown, cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 13000, write: 13000})}, 1},
		{"read a little", []timeline.TurnUsage{first, grown, cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 13000, read: 5000, write: 8000})}, 1},
		{"read just half", []timeline.TurnUsage{first, grown, cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 13000, read: 6000, write: 7000})}, 0},
		{"the Turn before cached nothing", []timeline.TurnUsage{cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 1000}), cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 1200, write: 1200})}, 0},
		// The person went back to an earlier message: a shorter request, which reads most of itself.
		{"went back and read most", []timeline.TurnUsage{first, grown, cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 6000, read: 5900, write: 100})}, 0},
		{"went back and read little", []timeline.TurnUsage{first, grown, cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 6000, read: 2000, write: 4000})}, 1},
		{"two misses", []timeline.TurnUsage{first, cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 10000, write: 10000}), cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 10000, write: 10000})}, 2},
	} {
		got, ok := a.usage.cacheOf(cacheFacts{Requests: c.turns, Now: start})
		if !ok {
			t.Errorf("%s: no cache", c.name)
			continue
		}
		if got.Misses != c.want || got.Why != "" {
			t.Errorf("%s: %d misses because %q, want %d and no reason", c.name, got.Misses, got.Why, c.want)
		}
	}
}

// The last miss is put down to the first reason that holds, and to none when
// none does.
func TestCacheWhyTheLastMissHappened(t *testing.T) {
	a := costApp()
	before := withSetup(cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 10000, write: 10000}), 100)
	beforeBeta := withSetup(cachedTurn(turnSpec{number: 1, model: "p/beta", input: 10000, write: 10000}), 100)
	missed := func(model string, minutes float64, setup int) timeline.TurnUsage {
		return withSetup(cachedTurn(turnSpec{number: 2, model: model, minutes: minutes, input: 10000, write: 10000}), setup)
	}
	compacted := missed("p/alpha", 1, 100)
	compacted.Compacted = true
	for _, c := range []struct {
		name     string
		requests []timeline.TurnUsage
		want     string
	}{
		{"the model changed", []timeline.TurnUsage{before, missed("p/beta", 1, 100)}, "Model changed"},
		{"the model changed and a compaction came", []timeline.TurnUsage{before, compacted}, "Compacted"},
		{"a compaction with a model between", []timeline.TurnUsage{before, {Model: "p/alpha", Usage: models.Usage{InputTokens: 9000}}, missed("p/alpha", 1, 100)}, "Compacted"},
		{"a compaction that failed between", []timeline.TurnUsage{before, failedCompaction, missed("p/alpha", 1, 100)}, ""},
		{"idle too long", []timeline.TurnUsage{before, missed("p/alpha", 61, 100)}, "Idle too long"},
		{"idle just in time", []timeline.TurnUsage{before, missed("p/alpha", 60, 200)}, "Setup changed"},
		{"the provider's time not known", []timeline.TurnUsage{beforeBeta, missed("p/beta", 600, 100)}, ""},
		{"setup changed", []timeline.TurnUsage{before, missed("p/alpha", 1, 120)}, "Setup changed"},
		{"setup not known", []timeline.TurnUsage{before, cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 10000, write: 10000})}, ""},
		{"nothing explains it", []timeline.TurnUsage{before, missed("p/alpha", 1, 100)}, ""},
	} {
		got, ok := a.usage.cacheOf(cacheFacts{Requests: c.requests, Now: start})
		if !ok || got.Misses != 1 || got.Why != c.want {
			t.Errorf("%s: %d misses because %q (cache %v), want one because %q", c.name, got.Misses, got.Why, ok, c.want)
		}
	}
	// The reason of the last miss is told, not that of an earlier one.
	healthy := cachedTurn(turnSpec{number: 3, model: "p/alpha", minutes: 2, input: 12000, read: 10000, write: 2000})
	again := cachedTurn(turnSpec{number: 4, model: "p/alpha", minutes: 3, input: 12000, write: 12000})
	if got, _ := a.usage.cacheOf(cacheFacts{Requests: []timeline.TurnUsage{before, missed("p/beta", 1, 100), healthy, again}, Now: start}); got.Misses != 2 || got.Why != "" {
		t.Errorf("two misses: %d because %q, want 2 and no reason", got.Misses, got.Why)
	}
}

// What the cache saved is known when the cost is, and nothing while what was
// written has not been read.
func TestCacheSaved(t *testing.T) {
	a := costApp()
	written := cachedTurn(turnSpec{number: 1, model: "p/alpha", input: 10000, write: 10000})
	read := cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 10000, read: 10000})
	for name, c := range map[string]struct {
		requests []timeline.TurnUsage
		want     string
	}{
		"only written":   {[]timeline.TurnUsage{written}, "Nothing yet"},
		"read as well":   {[]timeline.TurnUsage{written, cachedTurn(turnSpec{number: 2, model: "p/alpha", minutes: 1, input: 11000, read: 11000})}, "$0.022"},
		"no rates":       {[]timeline.TurnUsage{written, cachedTurn(turnSpec{number: 2, model: "p/bare", minutes: 1, input: 10000, read: 10000})}, ""},
		"another model":  {[]timeline.TurnUsage{cachedTurn(turnSpec{number: 1, model: "p/beta", input: 8000, read: 6000})}, "$0.011"},
		"read, no write": {[]timeline.TurnUsage{read}, "$0.027"},
	} {
		// alpha saves 10000 tokens read at 3 less 0.3 per million, $0.027, and
		// loses 10000 written at 3.75 less 3, $0.0075; read 11000, it saves $0.0297. beta, at the tier above
		// 5000 tokens, saves 6000 read at 2 less 0.2, $0.0108.
		got, ok := a.usage.cacheOf(cacheFacts{Requests: c.requests, Now: start})
		if !ok || got.Saved != c.want {
			t.Errorf("%s: saved %q (cache %v), want %q", name, got.Saved, ok, c.want)
		}
	}
}

// The cache ends its provider's time after the last request started; a
// compaction since ends it at once, and a model that does not say has no end.
func TestCacheEnds(t *testing.T) {
	a := costApp()
	turn := cachedTurn(turnSpec{number: 1, model: "p/alpha", minutes: 10, input: 1000, write: 1000})
	at := func(minutes float64) time.Time { return start.Add(time.Duration(minutes * float64(time.Minute))) }
	for _, c := range []struct {
		name      string
		requests  []timeline.TurnUsage
		compacted bool
		now       time.Time
		want      cacheEnd
	}{
		{"an hour from the start", []timeline.TurnUsage{turn}, false, at(10), cacheEnd{true, "1h", false, time.Minute}},
		{"42 minutes left", []timeline.TurnUsage{turn}, false, at(28), cacheEnd{true, "42m", false, time.Minute}},
		{"seconds into a minute", []timeline.TurnUsage{turn}, false, at(28.5), cacheEnd{true, "42m", false, 30 * time.Second}},
		{"near", []timeline.TurnUsage{turn}, false, at(60), cacheEnd{true, "10m", true, time.Minute}},
		{"near, in the last 5 minutes", []timeline.TurnUsage{turn}, false, at(65), cacheEnd{true, "5m", true, time.Minute}},
		{"just above near", []timeline.TurnUsage{turn}, false, at(59.5), cacheEnd{true, "11m", false, 30 * time.Second}},
		{"the last minute", []timeline.TurnUsage{turn}, false, at(69.5), cacheEnd{true, "<1m", true, 30 * time.Second}},
		{"over", []timeline.TurnUsage{turn}, false, at(70), cacheEnd{true, "Expired", false, 0}},
		{"long over", []timeline.TurnUsage{turn}, false, at(500), cacheEnd{true, "Expired", false, 0}},
		{"after a compaction", []timeline.TurnUsage{turn}, true, at(11), cacheEnd{true, "Compacted", false, 0}},
		{"after a compaction's request", []timeline.TurnUsage{turn, {Model: "p/alpha", Usage: models.Usage{InputTokens: 9}}}, false, at(11), cacheEnd{true, "Compacted", false, 0}},
		{"after a compaction that failed", []timeline.TurnUsage{turn, failedCompaction}, false, at(28), cacheEnd{true, "42m", false, time.Minute}},
		{"a request not answered yet is passed over", []timeline.TurnUsage{turn, {Number: 2, StartedAt: at(20)}}, false, at(28), cacheEnd{true, "42m", false, time.Minute}},
		{"a Turn counts once its reply ended, as its tools run", []timeline.TurnUsage{turn, {Number: 2, Model: "p/alpha", StartedAt: at(20)}}, false, at(28), cacheEnd{true, "52m", false, time.Minute}},
		{"a Turn that compacted counts once its reply ended", []timeline.TurnUsage{turn, {Number: 2, Model: "p/alpha", StartedAt: at(20), Compacted: true}}, false, at(28), cacheEnd{true, "52m", false, time.Minute}},
		{"a Turn that compacted and is not answered yet", []timeline.TurnUsage{turn, {Number: 2, Compacted: true}}, false, at(28), cacheEnd{true, "Compacted", false, 0}},
		{"no minutes known", []timeline.TurnUsage{cachedTurn(turnSpec{number: 1, model: "p/beta", minutes: 10, input: 1000, write: 1000})}, false, at(11), cacheEnd{}},
		{"no start known", []timeline.TurnUsage{{Number: 1, Model: "p/alpha", Usage: models.Usage{InputTokens: 9}}}, false, at(11), cacheEnd{}},
		{"nothing used", []timeline.TurnUsage{{Number: 1, Model: "p/alpha"}}, false, at(11), cacheEnd{}},
	} {
		if got := a.usage.cacheEnds(cacheFacts{Requests: c.requests, Compacted: c.compacted, Now: c.now}); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The countdown reads minutes rounded up, and says when it reads otherwise
// next.
func TestCountdown(t *testing.T) {
	for _, c := range []struct {
		left time.Duration
		text string
		next time.Duration
	}{
		{-time.Second, "Expired", 0},
		{0, "Expired", 0},
		{time.Second, "<1m", time.Second},
		{time.Minute, "<1m", time.Minute},
		{time.Minute + 1, "2m", 1},
		{90 * time.Second, "2m", 30 * time.Second},
		{42 * time.Minute, "42m", time.Minute},
		{42*time.Minute - time.Second, "42m", 59 * time.Second},
		{59 * time.Minute, "59m", time.Minute},
		{60 * time.Minute, "1h", time.Minute},
		{61 * time.Minute, "1h 01m", time.Minute},
		{65 * time.Minute, "1h 05m", time.Minute},
		{120 * time.Minute, "2h", time.Minute},
		{125*time.Minute + time.Second, "2h 06m", time.Second},
	} {
		text, next := countdown(c.left)
		if text != c.text || next != c.next {
			t.Errorf("countdown(%v) = %q, %v; want %q, %v", c.left, text, next, c.text, c.next)
		}
		// The text holds until next has passed, and reads otherwise once it has.
		if c.next > 0 {
			if again, _ := countdown(c.left - c.next + 1); again != c.text {
				t.Errorf("countdown(%v) changed to %q before %v", c.left, again, c.next)
			}
			if again, _ := countdown(c.left - c.next); again == c.text {
				t.Errorf("countdown(%v) is still %q after %v", c.left, again, c.next)
			}
		}
	}
}

// The end of the cache stands after a clock while it is a time, and after the
// mark of a compaction once a compaction ended it, since that is no time.
func TestEndsMarkSaysWhatEndedTheCache(t *testing.T) {
	for _, c := range []struct {
		end  cacheEnd
		want *ui.SVG
	}{
		{cacheEnd{Known: true, Text: "52m"}, clockIcon},
		{cacheEnd{Known: true, Text: "Expired"}, clockIcon},
		{cacheEnd{Known: true, Text: endsCompacted}, iconCompaction},
	} {
		if got := endsMark(c.end); got != c.want {
			t.Errorf("the end %q stands after the wrong mark", c.end.Text)
		}
	}
}
