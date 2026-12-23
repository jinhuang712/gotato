package window

import (
	s "github.com/egoist/mygo/style"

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

// tokenNames name the kinds of token as the person reads them.
var tokenNames = [tokenKinds]string{"Cache hit", "Cache write", "Not cached", "Output"}

// tokenInks are their colors, which are those of parts of the Context.
var tokenInks = [tokenKinds]int{partSegments, partNotices, partTools, partConversation}

// tokenInk is the color of a kind of token, wherever the window shows it.
func (k kit) tokenInk(kind tokenKind) s.Color { return k.look.parts[tokenInks[kind]] }

// tokenCounts is how many tokens there are of each kind.
type tokenCounts [tokenKinds]uint64

func tokensOf(u models.Usage) tokenCounts {
	input := timeline.SplitInput(u)
	return tokenCounts{tokenHit: input.Read, tokenWrite: input.Written, tokenFresh: input.Fresh, tokenOutput: u.OutputTokens}
}

// input is all the tokens sent.
func (c tokenCounts) input() uint64 { return c[tokenHit] + c[tokenWrite] + c[tokenFresh] }

// share is the part of the input that a kind of it is, between 0 and 1.
func (c tokenCounts) share(kind tokenKind) float64 {
	if c.input() == 0 {
		return 0
	}
	return float64(c[kind]) / float64(c.input())
}
