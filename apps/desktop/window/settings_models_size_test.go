package window

import "testing"

// A size is read as a person types it.
func TestParseSize(t *testing.T) {
	for text, want := range map[string]int{"250k": 250_000, "1M": 1_000_000, "1.5m": 1_500_000, "250,000": 250_000, " 64 K ": 64_000, "": 0, "Nearly full": 0} {
		if got, ok := parseSize(text); !ok || got != want {
			t.Errorf("parseSize(%q) = %d, %v, want %d", text, got, ok, want)
		}
	}
	for _, text := range []string{"big", "-5k", "0", "k"} {
		if _, ok := parseSize(text); ok {
			t.Errorf("parseSize(%q) is a size", text)
		}
	}
}
