package window

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// This file writes numbers as the person reads them: a count, a share, a size
// and a rate. Each is rounded first and takes its unit after, so that a number
// just under a step reads as the step and never as a form of its own: 1M, not
// 1000k.

// notKnown stands for a measure that is not known.
const notKnown = "—"

// plural writes n things, with "es" after a word that ends in "ch" or
// "ss".
func plural(n int, word string) string { return grouped(n) + " " + pluralWord(n, word) }

// pluralWord is the word for n things.
func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	if end := word[len(word)-2:]; end == "ch" || end == "ss" {
		word += "e"
	}
	return word + "s"
}

// groupDigits is how many digits stand between two commas.
const groupDigits = 3

// grouped writes a count with a comma between its thousands: 52,927.
func grouped(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - groupDigits; i > 0; i -= groupDigits {
		text = text[:i] + "," + text[i:]
	}
	return text
}

// outOf is how many of all there are, such as the steps done of a plan.
type outOf struct{ n, all int }

// The forms an outOf is written in: beside a title, at the end of a line of a
// small card, in a sentence, and what follows the first number when that is a
// figure of its own.
func (c outOf) spaced() string { return grouped(c.n) + " " + c.after() }
func (c outOf) tight() string  { return grouped(c.n) + "/" + grouped(c.all) }
func (c outOf) words() string  { return grouped(c.n) + " of " + grouped(c.all) }
func (c outOf) after() string  { return "/ " + grouped(c.all) }

// The counts a number is written in past them. From wholeThousands on a card
// writes the thousands with no decimal.
const (
	thousand       = 1000
	wholeThousands = 10 * thousand
	million        = 1000 * thousand
)

// thousands writes a count in a few characters, for a card: 820, 4.1k, 38k, 1M.
func thousands(n int) string { return scaled(n, wholeThousands) }

// fineThousands writes a count to a tenth of a thousand, for a page, which has
// the room for it: 820, 4.1k, 38.4k, 1M.
func fineThousands(n int) string { return scaled(n, million) }

// scaled writes a count in thousands, to a tenth under whole, or in millions.
func scaled(n, whole int) string {
	if n < thousand {
		return strconv.Itoa(n)
	}
	places := 1
	if n >= whole {
		places = 0
	}
	if v := rounded(float64(n)/thousand, places); v < thousand {
		return trimmed(v, places) + "k"
	}
	return trimmed(float64(n)/million, 1) + "M"
}

// countTick writes a count on the axis of a chart.
func countTick(v float64) string { return fineThousands(int(math.Round(v))) }

// tokensText writes a count of tokens with its unit.
func tokensText(n int) string { return fineThousands(n) + " " + pluralWord(n, "token") }

// decimalBase is the base that decimals are counted in.
const decimalBase = 10

// rounded takes a number to a count of decimals, a half away from nothing.
func rounded(v float64, places int) float64 {
	scale := math.Pow(decimalBase, float64(places))
	return math.Round(v*scale) / scale
}

// decimal writes a number with a set count of decimals, so that numbers under
// each other line up. It rounds as rounded does, which strconv does not at a
// half: a choice made by the one must hold for the other.
func decimal(v float64, places int) string {
	return strconv.FormatFloat(rounded(v, places), 'f', places, 64)
}

// trimmed writes a number with as many decimals as it needs, up to places.
func trimmed(v float64, places int) string {
	text := decimal(v, places)
	if places == 0 {
		return text
	}
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
}

// percent turns a share into a percentage, and half is half of one.
const (
	percent = 100
	half    = 0.5
)

// shareText writes a share between 0 and 1 in whole percent, and fineShare to a
// tenth of one, for a hit rate, which moves by little, and for what the MCP
// servers take of a context window, which is little. A share above nothing
// never reads as none: it is "<1%" or "<0.1%".
func shareText(v float64) string { return shareTo(v, 0) }
func fineShare(v float64) string { return shareTo(v, 1) }

func shareTo(v float64, places int) string {
	v *= percent
	if v > 0 && rounded(v, places) == 0 {
		return "<" + decimal(math.Pow(decimalBase, -float64(places)), places) + "%"
	}
	return decimal(v, places) + "%"
}

// changeOf writes a change by a share in whole percent, such as "+3%".
func changeOf(share float64) string {
	switch p := math.Round(share * percent); {
	case p < 0:
		return fmt.Sprintf("\u2212%.0f%%", -p)
	case p > 0:
		return fmt.Sprintf("+%.0f%%", p)
	}
	return "0%"
}

// The units of memory, in bytes.
const (
	megabyte = 1 << 20
	gigabyte = 1 << 30
)

// memoryText writes a size in memory: 84 MB, 1.5 GB. The least it says is 1 MB.
func memoryText(bytes int64) string {
	if v := math.Round(float64(bytes) / megabyte); v < gigabyte/megabyte {
		return decimal(max(1, v), 0) + " MB"
	}
	return trimmed(float64(bytes)/gigabyte, 1) + " GB"
}

// The units of the length of a text, in bytes, which are those of a file's size.
const (
	thousandBytes = 1_000
	millionBytes  = 1_000_000
)

// lengthText writes how long a text is: 48 KB, 1.5 MB. The least it says is 1 KB.
func lengthText(bytes int) string {
	if v := math.Round(float64(bytes) / thousandBytes); v < millionBytes/thousandBytes {
		return decimal(max(1, v), 0) + " KB"
	}
	return trimmed(float64(bytes)/millionBytes, 1) + " MB"
}

// rateText writes a count of tokens a second as thousands does, and nothing for
// one that is not known. Its unit is perSecond.
func rateText(rate float64) string {
	if math.IsNaN(rate) || rate <= 0 {
		return ""
	}
	return thousands(int(math.Round(rate)))
}

// perSecond is the unit of rateText.
const perSecond = "tok/s"
