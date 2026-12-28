package window

import (
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// tokenKind is a kind of token of a request, as the provider prices it.
type tokenKind int

// The kinds of token: the input read from the prompt cache, written to it and
// sent fresh, and the output.
const (
	tokenHit tokenKind = iota
	tokenWrite
	tokenFresh
	tokenOutput
	tokenKinds
)

// inputKinds is how many kinds are input. They stand before the output.
const inputKinds = tokenOutput

// tokenSigns are the signs of the kinds of token, which have no icons. Their
// colors are those of parts of the Context.
var tokenSigns = [tokenKinds]sign{
	tokenHit:    {name: "Cache hit", ink: partSigns[partSegments].ink},
	tokenWrite:  {name: "Cache write", ink: partSigns[partNotices].ink},
	tokenFresh:  {name: "Not cached", ink: partSigns[partTools].ink},
	tokenOutput: {name: "Output", ink: partSigns[partConversation].ink},
}

// tokenCounts is how many tokens there are of each kind.
type tokenCounts [tokenKinds]uint64

func tokensOf(u models.Usage) tokenCounts {
	input := timeline.SplitInput(u)
	return tokenCounts{tokenHit: input.Read, tokenWrite: input.Written, tokenFresh: input.Fresh, tokenOutput: u.OutputTokens}
}

// input is all the tokens sent.
func (c tokenCounts) input() uint64 { return c[tokenHit] + c[tokenWrite] + c[tokenFresh] }

// cached reports whether any of the input was read from the cache or written to
// it. A provider that says neither has no cache to measure.
func (c tokenCounts) cached() bool { return c[tokenHit]+c[tokenWrite] > 0 }

// share is the part of the input that a kind of it is, between 0 and 1.
func (c tokenCounts) share(kind tokenKind) float64 {
	if c.input() == 0 {
		return 0
	}
	return float64(c[kind]) / float64(c.input())
}
