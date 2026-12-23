package window

import (
	"fmt"
	"math"
	"strconv"
)

// This file writes numbers as the person reads them: a count of things, a
// count in full, and a count in a few characters.

// plural writes n things, with "es" after a word that ends in "ch" or
// "ss".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if end := word[len(word)-2:]; end == "ch" || end == "ss" {
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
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

// The counts a number of tokens is written in past them. From wholeThousands on
// the thousands have no decimal.
const (
	thousand       = 1000
	wholeThousands = 10 * thousand
	million        = 1000 * thousand
)

// thousands writes a count of tokens in a few characters: 820, 4.1k, 38k,
// 1M.
func thousands(n int) string {
	switch {
	case n < thousand:
		return strconv.Itoa(n)
	case n < wholeThousands:
		return fmt.Sprintf("%.1fk", float64(n)/thousand)
	case n < million:
		return fmt.Sprintf("%dk", n/thousand)
	case n%million == 0:
		return fmt.Sprintf("%dM", n/million)
	default:
		return fmt.Sprintf("%.1fM", float64(n)/million)
	}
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
