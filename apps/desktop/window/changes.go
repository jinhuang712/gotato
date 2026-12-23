package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The kinds of what happened to a file, in the order a card lists them: the
// kinds of change, and a file that was only read.
const (
	kindNew = iota
	kindChanged
	kindDeleted
	kindOnlyRead
	kindCount
)

// kindWords name the kinds.
var kindWords = [kindCount]string{"new", "changed", "deleted", "read"}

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

// changeSum is what a conversation changed and read in numbers: each kind, and
// the files a command counted and did not name, whose kind is not known.
type changeSum struct {
	kinds [kindCount]changeCount
	more  int
}

// held are the kinds that hold a file.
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

// changed counts the changed files, and those not named.
func (c changeSum) changed() int { return c.total().files - c.kinds[kindOnlyRead].files }

// tallies counts each kind that holds a file, in the color inks gives it.
func (c changeSum) tallies(inks [kindCount]s.Color) []tally {
	var out []tally
	for _, kind := range c.held() {
		out = append(out, tally{kindIcons[kind], inks[kind], c.kinds[kind].files, kindWords[kind]})
	}
	return out
}

// words says every kind that holds a file, "2 new, 1 deleted, 5 read".
func (c changeSum) words() string { return wordsOf(c.tallies([kindCount]s.Color{})) }

// changes are the files a conversation changed, those it only read, latest read
// first, and their numbers.
type changes struct {
	files []timeline.FileChange
	reads []usedItem
	sum   changeSum
}

// changesOf counts the files of a ledger. A file that was read and changed
// counts as changed alone.
func changesOf(l timeline.Ledger) changes {
	out := changes{files: l.Changed, reads: readFiles(l), sum: changeSum{more: l.ChangedMore}}
	out.sum.kinds[kindOnlyRead].files = len(out.reads)
	for _, f := range l.Changed {
		n := &out.sum.kinds[changeKind(f)]
		*n = n.plus(linesOf(f))
	}
	return out
}

// filesView is what the open conversation changed and read: the card of the
// files, their page and the diff of one.
type filesView struct {
	// a is the App the files belong to.
	a *App
	// changes is what the open conversation changed.
	changes *ui.Memo[changes]
}

func newFilesView(a *App) filesView { return filesView{a: a} }

// followChanges keeps what the open conversation changed and read, so that the cards
// read it again as a file changes and not on every Event.
func (v *filesView) followChanges() {
	v.changes = ui.NewMemoFunc(func() changes {
		cv := v.a.convs.current()
		if cv == nil {
			return changes{}
		}
		return changesOf(cv.state().Ledger())
	}, func(x, y changes) bool {
		return x.sum == y.sum && slices.Equal(x.files, y.files) && slices.Equal(x.reads, y.reads)
	})
}
