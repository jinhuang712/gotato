package window

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// The kinds of input add up to it, and no share passes the whole, also when a
// provider reports more tokens from the cache than it was sent.
func TestTheKindsOfInputAddUp(t *testing.T) {
	for _, u := range []models.Usage{
		{}, {InputTokens: 1000, CacheReadTokens: 600, CacheWriteTokens: 300, OutputTokens: 50}, {InputTokens: 100, CacheReadTokens: 90, CacheWriteTokens: 90},
	} {
		tokens, shares := tokensOf(u), 0.0
		for kind := range inputKinds {
			shares += tokens.share(kind)
		}
		if tokens.input() < u.InputTokens || tokens[tokenOutput] != u.OutputTokens || shares > 1+1e-9 {
			t.Errorf("%+v splits as %v, with shares of %v", u, tokens, shares)
		}
	}
}
