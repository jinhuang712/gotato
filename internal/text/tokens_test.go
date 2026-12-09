package text

import "testing"

// TestTokensOfRoundsUp holds the bytes/4 heuristic: a part of a token counts as one.
func TestTokensOfRoundsUp(t *testing.T) {
	for bytes, want := range map[int]int{0: 0, 1: 1, 4: 1, 5: 2, 8: 2, 4001: 1001} {
		if got := TokensOf(bytes); got != want {
			t.Errorf("TokensOf(%d) = %d, want %d", bytes, got, want)
		}
	}
}
