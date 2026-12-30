package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file is the find field of the page of the files.

// findInFile is what the field says before a word is in it.
const findInFile = "Find in this file"

// lineHit is a match of the find field in a file: the nth in a line, which the row at
// holds. before is the number that the line had before the changes, where that row is a
// fold, and else 0.
type lineHit struct {
	spot   lineSpot
	nth    int
	at     int
	before int
}

// lineHits are the matches in rows, in their order. held gives the lines of a fold.
func lineHits(rows []deskRow, looksFor search, held func(fold deskRow) []sourceLine) []lineHit {
	if len(looksFor.needles) == 0 {
		return nil
	}
	var hits []lineHit
	add := func(hit lineHit, text string) {
		for hit.nth = range looksFor.places(text) {
			hits = append(hits, hit)
		}
	}
	for at, r := range rows {
		if r.kind == deskFold {
			for i, line := range held(r) {
				add(lineHit{spot: lineSpot{path: r.path, no: line.no}, at: at, before: r.before + i}, line.text)
			}
		}
		for _, spot := range r.spots() {
			add(lineHit{spot: spot, at: at}, r.lineOf(spot).text)
		}
	}
	return hits
}

// looks has the list look for the text of the find field, mark it, and go to the
// current match.
func (l *codeList) looks() {
	f := l.find
	if f == nil {
		return
	}
	l.hits = ui.NewMemoFunc(func() []lineHit {
		if !f.open.Get() {
			return nil
		}
		return lineHits(l.rows(), f.search(), l.held)
	}, slices.Equal)
	c, looked := ui.Current(), f.query.Peek()
	ui.Watch(f.moves.Get, func(int, int) {
		if words := f.query.Peek(); words != looked {
			looked = words
			f.at.Set(l.firstHit(l.hits.Peek()))
		}
		hit, ok := l.currentHit(f.at.Peek(), l.hits.Peek())
		if !ok || !f.open.Peek() {
			return
		}
		if hit.before > 0 {
			l.unfoldTo(hit)
		}
		// The rows that a fold gives way to come first.
		c.Post(func() { l.bringIn(hit) })
	})
	f.bar(findInFile, func() int { return len(l.hits.Get()) })
}

// firstHit is the match that a new text starts at: the first from where the list is
// scrolled, or else the first that shows. Only where every match is in a fold does it
// open one, since the first letters of a word stand everywhere.
func (l *codeList) firstHit(hits []lineHit) int {
	first, _ := l.list.Visible()
	for _, r := range ui.Untrack(func() []deskRow { return l.notes.under(l.rows()) })[:first] {
		if r.kind == deskComment {
			first--
		}
	}
	if at := slices.IndexFunc(hits, func(h lineHit) bool { return h.before == 0 && h.at >= first }); at >= 0 {
		return at
	}
	return max(0, slices.IndexFunc(hits, func(h lineHit) bool { return h.before == 0 }))
}

func (l *codeList) currentHit(at int, hits []lineHit) (lineHit, bool) {
	if len(hits) == 0 {
		return lineHit{}, false
	}
	return hits[wrapAt(at, len(hits))], true
}

// bringIn scrolls to a match, unless it is in view.
func (l *codeList) bringIn(hit lineHit) {
	at := ui.Untrack(func() int { return l.rowOf(hit.spot) })
	if first, last := l.list.Visible(); at >= 0 && (at <= first || at >= last-1) {
		l.list.ScrollTo(at, s.Center)
	}
}

// spans are the runs of a line in the colors of its language, with the words that
// changed in it marked, and over them what the find field looks for.
func (l *codeList) spans(path string, line codeLine) []ui.Span {
	spans := l.inks.of(path, line)
	if l.find == nil || !l.find.open.Get() {
		return spans
	}
	now, ok := l.currentHit(l.find.at.Get(), l.hits.Get())
	return groundSpans(spans, l.find.search().places(line.text), func(place int) s.Color {
		if ok && now.spot == line.spot && now.nth == place {
			return colors.foundNow
		}
		return colors.found
	})
}

// search is what the field looks for. A binding that calls it follows the field.
func (f *finder) search() search {
	return findSpot{query: f.query.Get(), words: f.words.Get()}.search()
}

// marks are what the field finds in a page of Markdown as it reads.
func (f *finder) marks() *ui.TextHighlight {
	found := &ui.TextHighlight{
		Terms: func() []string {
			if !f.open.Get() {
				return nil
			}
			return f.search().needles
		},
		Color: colors.found, CurrentColor: colors.foundNow,
	}
	found.Current = func() int { return wrapAt(f.at.Get(), max(1, found.Count())) }
	return found
}

// heldBy are the lines that a fold holds.
func (d *fileDesk) heldBy(fold deskRow) []sourceLine {
	return d.texts.Get()[fold.path].now[fold.after-1 : fold.after-1+fold.hidden]
}

// unfoldTo shows the lines around a match that a fold holds.
func (d *fileDesk) unfoldTo(hit lineHit) {
	d.unfold(hit.spot.path, lineRange{hit.before - diffContext, hit.before + diffContext + 1})
}

// hasText reports whether what is open has a text to look in.
func (d *fileDesk) hasText() bool {
	hidden := d.picking.Get() && !d.wide()
	return !hidden && (d.allShown() || d.path.Get() != "" && d.written())
}

// pageFind is the find field of a file on the expanded page. has reports whether the
// page has a text to look in.
type pageFind struct {
	finder

	has func() bool
}

// newPageFind makes the find field of the page that is being built, which goes with it.
func (a *App) newPageFind(has func() bool) *pageFind {
	f := &pageFind{newFinder(a.prefs, func() {}), has}
	a.files.find.Set(f)
	ui.OnCleanup(func() {
		// Another page may be made before this one goes.
		if a.files.find.Peek() == f {
			a.files.find.Set(nil)
		}
	})
	return f
}

// dismiss closes the field, and reports false when it is closed.
func (f *pageFind) dismiss() bool {
	if !f.open.Peek() {
		return false
	}
	f.close()
	return true
}

// pageFindable reports whether the find shortcut is for the expanded page: that covers
// the conversation, or has the pointer, as for the wheel.
func (a *App) pageFindable() bool {
	f := a.files.find.Get()
	return f != nil && f.has() && (!a.edge.beside() || f.open.Get() || a.files.over.Get())
}

// findable reports whether there is something to find in.
func (a *App) findable() bool { return a.pageFindable() || a.talks() && a.convs.current() != nil }

// findHere opens the find field of what the person reads.
func (a *App) findHere() {
	if ui.Untrack(a.pageFindable) {
		a.files.find.Peek().show()
		return
	}
	a.find.show()
}
