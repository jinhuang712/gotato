package contract

import (
	"slices"
	"testing"
)

// The words of a search are its runs between spaces, in lower case, once
// each, in the order they first stand.
func TestSearchWords(t *testing.T) {
	cases := map[string][]string{
		"Refund  May\trefund": {"refund", "may"},
		"退款 五月":               {"退款", "五月"},
		" \t ":                nil,
	}
	for text, want := range cases {
		if got := SearchWords(text); !slices.Equal(got, want) {
			t.Errorf("SearchWords(%q) = %q, want %q", text, got, want)
		}
	}
}
