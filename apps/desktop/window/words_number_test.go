package window

import (
	"math"
	"testing"
)

// readsAs checks what a writer of numbers or times makes of each value.
func readsAs[T comparable](t *testing.T, name string, write func(T) string, want map[T]string) {
	t.Helper()
	for v, text := range want {
		if got := write(v); got != text {
			t.Errorf("%s(%v) = %q, want %q", name, v, got, text)
		}
	}
}

// A count in full has a comma between its thousands.
func TestGrouped(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 52927: "52,927", 1234567: "1,234,567"} {
		if got := grouped(n); got != want {
			t.Errorf("grouped(%d) = %q, want %q", n, got, want)
		}
	}
}

// A number just under a step reads as the step or as the value under it, and
// never in a form of its own such as 10.0k or 1000k.
func TestCountsAtTheirEdges(t *testing.T) {
	readsAs(t, "thousands", thousands, map[int]string{
		0: "0", 999: "999", 1000: "1k", 4120: "4.1k", 9949: "9.9k", 9950: "10k", 9999: "10k", 10_000: "10k", 38_499: "38k", 38_500: "39k",
		999_499: "999k", 999_500: "1M", 1_000_000: "1M", 1_048_576: "1M", 1_250_000: "1.3M", 141_242_938: "141.2M",
	})
	readsAs(t, "fineThousands", fineThousands, map[int]string{
		0: "0", 999: "999", 1000: "1k", 8000: "8k", 9_960: "10k", 38_400: "38.4k", 60_649: "60.6k", 200_000: "200k", 999_949: "999.9k", 999_950: "1M", 2_000_000: "2M",
	})
	readsAs(t, "countTick", countTick, map[float64]string{0: "0", 500: "500", 2000: "2k", 2500: "2.5k", 12_500: "12.5k", 30000: "30k", 2_000_000: "2M"})
	readsAs(t, "tokensText", tokensText, map[int]string{0: "0 tokens", 1: "1 token", 12_836: "12.8k tokens"})
}

func TestSharesAtTheirEdges(t *testing.T) {
	readsAs(t, "shareText", shareText, map[float64]string{0: "0%", 0.0001: "<1%", 0.004: "<1%", 0.005: "1%", 0.42: "42%", 1: "100%"})
	readsAs(t, "fineShare", fineShare, map[float64]string{0: "0.0%", 0.0004: "<0.1%", 0.0006: "0.1%", 0.735: "73.5%", 1: "100.0%"})
	readsAs(t, "changeOf", changeOf, map[float64]string{0: "0%", 0.004: "0%", 0.031: "+3%", -0.25: "\u221225%"})
}

func TestMemoryAtItsEdges(t *testing.T) {
	readsAs(t, "memoryText", memoryText, map[int64]string{
		0: "1 MB", 1 << 20: "1 MB", 84 << 20: "84 MB", 1<<30 - 1: "1 GB", 1 << 30: "1 GB", 3 << 29: "1.5 GB",
	})
}

func TestRates(t *testing.T) {
	readsAs(t, "rateText", rateText, map[float64]string{0: "", -1: "", 82.4: "82", 4120: "4.1k", 9999.7: "10k", 38_000: "38k"})
	if got := rateText(math.NaN()); got != "" {
		t.Errorf("a rate that is not known reads %q", got)
	}
	if got := metricText(speedRate, 9999.96); got != "10k" {
		t.Errorf("a rate just under the step of a chart reads %q", got)
	}
}

func TestPluralGroupsAndEnds(t *testing.T) {
	for want, got := range map[string]string{"1 match": plural(1, "match"), "2 matches": plural(2, "match"), "1,200 messages": plural(1200, "message"), "0 tools": plural(0, "tool")} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A count of others is written in the same digits wherever it stands, and so is
// the count of a tally.
func TestACountOfOthersIsGrouped(t *testing.T) {
	c := outOf{1234, 5678}
	if c.words() != "1,234 of 5,678" || c.tight() != "1,234/5,678" || c.spaced() != "1,234 / 5,678" {
		t.Errorf("%+v reads %q, %q and %q", c, c.words(), c.tight(), c.spaced())
	}
	if got := (tally{n: 1234, word: "files"}).says(); got != "1,234 files" {
		t.Errorf("a tally reads %q", got)
	}
}
