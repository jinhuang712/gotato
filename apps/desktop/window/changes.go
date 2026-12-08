package window

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The kinds of change a file had, in the order a card lists them.
const (
	kindNew = iota
	kindChanged
	kindDeleted
	kindCount
)

// kindWords name the kinds of change.
var kindWords = [kindCount]string{"new", "changed", "deleted"}

// changeKind is the kind of change a file had.
func changeKind(f timeline.FileChange) int {
	switch {
	case f.Deleted:
		return kindDeleted
	case f.Created:
		return kindNew
	default:
		return kindChanged
	}
}

// changeCount counts files, and the lines added to them and removed. A
// command's change counts no lines.
type changeCount struct{ files, added, removed int }

// linesOf counts the lines of one file, and none of one that is gone.
func linesOf(f timeline.FileChange) changeCount {
	if f.Deleted {
		return changeCount{files: 1}
	}
	return changeCount{1, f.Added, f.Removed}
}

// plus adds up two counts.
func (c changeCount) plus(d changeCount) changeCount {
	return changeCount{c.files + d.files, c.added + d.added, c.removed + d.removed}
}

// up writes the lines added, "" for none.
func (c changeCount) up() string {
	if c.added == 0 {
		return ""
	}
	return "+" + thousands(c.added)
}

// down writes the lines removed, "" for none.
func (c changeCount) down() string {
	if c.removed == 0 {
		return ""
	}
	return "−" + thousands(c.removed)
}

// changeSum is what a conversation changed in numbers: each kind of change,
// and the files a command counted and did not name, whose kind is not known.
type changeSum struct {
	kinds [kindCount]changeCount
	more  int
}

// held are the kinds of change that a file had.
func (c changeSum) held() []int {
	var held []int
	for kind, n := range c.kinds {
		if n.files > 0 {
			held = append(held, kind)
		}
	}
	return held
}

// total counts the files of every kind, and those not named.
func (c changeSum) total() changeCount {
	all := changeCount{files: c.more}
	for _, n := range c.kinds {
		all = all.plus(n)
	}
	return all
}

// word says one kind of change, "2 new".
func (c changeSum) word(kind int) string {
	return fmt.Sprint(c.kinds[kind].files, " ", kindWords[kind])
}

// words says every kind of change, "2 new, 1 deleted".
func (c changeSum) words() string {
	var out []string
	for _, kind := range c.held() {
		out = append(out, c.word(kind))
	}
	return strings.Join(out, ", ")
}

// changes are the files a conversation changed, and their numbers.
type changes struct {
	files []timeline.FileChange
	sum   changeSum
}

// changesOf counts the changed files of a ledger.
func changesOf(l timeline.Ledger) changes {
	out := changes{files: l.Changed, sum: changeSum{more: l.ChangedMore}}
	for _, f := range l.Changed {
		n := &out.sum.kinds[changeKind(f)]
		*n = n.plus(linesOf(f))
	}
	return out
}

// followChanges keeps what the open conversation changed, so that the cards
// read it again as a file changes and not on every Event.
func (a *App) followChanges() {
	a.onFile = ui.NewSignal("")
	a.changes = ui.NewMemoFunc(func() changes {
		cv := a.conv()
		if cv == nil {
			return changes{}
		}
		return changesOf(cv.state().Ledger())
	}, func(x, y changes) bool { return x.sum == y.sum && slices.Equal(x.files, y.files) })
}
