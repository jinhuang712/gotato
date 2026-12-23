package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sign is how one of a set of things shows itself, wherever the window shows it:
// its name, its icon and its color. A set has one table of signs in the order of
// its kinds, and what travels is the kind, never its place or its words. A set
// that has no icons or no colors leaves them out.
type sign struct {
	name string
	mark *ui.SVG
	ink  s.Color
}

// word is the name as it stands inside a line.
func (g sign) word() string { return strings.ToLower(g.name) }

// tally counts n of the thing.
func (g sign) tally(n int) tally { return tally{g.mark, g.ink, n, g.word()} }
