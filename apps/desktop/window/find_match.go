package window

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// findHit is one match of the find field: the key of the row of the stream that
// holds it, whether that row is a fold to open, and the item.
type findHit struct {
	row, item string
	folded    bool
	whole     bool // mark the row when there is no visible word
	markdown  bool // the renderer reveals the word within the row
}

// findSpot is what the texts of a conversation mark: the text the find
// field looks for, whether it looks for each of its words apart, and the
// item of its current match, as the nth of the matches in that item; the
// zero one marks nothing.
type findSpot struct {
	query, item string
	words       bool
	nth         int
}

// search is what the find field looks for in a text: needles are the words a
// match is one of, or the whole query alone.
type search struct {
	needles []string
	words   bool
}

// search is what spot looks for, and looks for nothing with no query.
func (s findSpot) search() search {
	switch {
	case s.query == "":
		return search{}
	case s.words:
		return search{contract.SearchWords(s.query), true}
	default:
		return search{needles: []string{s.query}}
	}
}

// places are the matches in text, with no regard to case.
func (s search) places(text string) []textPlace {
	return matchPlaces([]rune(strings.ToLower(text)), s.needles)
}

// findSpotOf is what the field looks for with the current match at among hits,
// and the zero one with no hit to mark.
func findSpotOf(hits []findHit, at int, looksFor findSpot) findSpot {
	hit, ok := currentHit(hits, at)
	if !ok {
		return findSpot{}
	}
	for _, h := range hits[:wrapAt(at, len(hits))] {
		if h.item == hit.item {
			looksFor.nth++
		}
	}
	looksFor.item = hit.item
	return looksFor
}

// findTexts keeps the visible text of finished replies and the recaps of calls
// while Find is open. A keystroke or a streaming update need not parse the
// whole history again.
type findTexts struct {
	replies map[string]string
	recaps  map[*timeline.ToolCall]string
}

// newFindTexts returns a findTexts that has read nothing yet.
func newFindTexts() findTexts {
	return findTexts{map[string]string{}, map[*timeline.ToolCall]string{}}
}

// hits lists every match of the query in the rows, in order: each time
// the text of a message, a reply or a tool call's line at a detail level holds
// one, matched as plain text with no regard to case, as markedRuns marks them.
func (texts findTexts) hits(rows []streamRow, spot findSpot, detail string) []findHit {
	looksFor := spot.search()
	if len(looksFor.needles) == 0 {
		return nil
	}
	var hits []findHit
	for _, r := range rows {
		items := r.work
		if r.kind == rowItem {
			items = []*timeline.Item{r.item}
		}
		for _, it := range items {
			n, hit := looksFor.matches(it, texts.text(it, detail))
			hit.row, hit.folded = r.key(), r.folds()
			for range n {
				hits = append(hits, hit)
			}
		}
	}
	return hits
}

// matches counts visible words and determines how to reveal them. A
// global result may only match a hidden link destination. In that case
// keep one stop at the reply instead of counting invisible words.
func (s search) matches(it *timeline.Item, text string) (int, findHit) {
	n := len(s.places(text))
	if n == 0 && s.words && isText(it) {
		source := strings.ToLower(it.Text)
		if slices.ContainsFunc(s.needles, func(word string) bool { return strings.Contains(source, word) }) {
			return 1, findHit{item: it.ID, whole: true}
		}
	}
	return n, findHit{item: it.ID, whole: it.Kind == timeline.ItemNotice, markdown: isText(it)}
}

// targetHit is the index of the first of hits in the item of target, when
// target is an item of the conversation id, and -1 otherwise.
func targetHit(hits []findHit, target findTarget, id string) int {
	if target.session != id || target.item == "" {
		return -1
	}
	return slices.IndexFunc(hits, func(h findHit) bool { return h.item == target.item })
}

// text is the text of an item the find field looks in, as the item
// shows it at a detail level.
func (texts findTexts) text(it *timeline.Item, detail string) string {
	switch it.Kind {
	case timeline.ItemUser:
		if reports(it) {
			return "" // Its card stands for it.
		}
		return written(sentWords(it), byLabel(handedOf(it)))
	case timeline.ItemReply:
		if text, ok := texts.replies[it.Text]; ok {
			return text
		}
		text := replyText(it.Text)
		if !it.Streaming {
			texts.replies[it.Text] = text
		}
		return text
	case timeline.ItemNotice:
		return it.Text
	case timeline.ItemTool:
		if delegates(it) {
			return agentName(it.Tool)
		}
		return toolTextOf(it.Tool, texts.recap(it.Tool), detail).drawn()
	}
	return ""
}

// recap is the recap of a call, whose arguments never change.
func (texts findTexts) recap(t *timeline.ToolCall) string {
	recap, ok := texts.recaps[t]
	if !ok {
		recap = toolRecap(t)
		texts.recaps[t] = recap
	}
	return recap
}

// wrapAt is the index among count matches of the match at, which counts
// from the first and wraps around both ends.
func wrapAt(at, count int) int {
	return (at%count + count) % count
}

// currentHit is the current match, and false when there is none.
func currentHit(hits []findHit, at int) (findHit, bool) {
	if len(hits) == 0 {
		return findHit{}, false
	}
	return hits[wrapAt(at, len(hits))], true
}

// markedRow is the key of the row of the current match, or "" for none
// or for a match its item marks in its text.
func markedRow(hits []findHit, at int) string {
	hit, ok := currentHit(hits, at)
	if !ok || !hit.whole {
		return ""
	}
	return hit.row
}

// move moves the current match by step, and brings it into view.
func (f *finder) move(step int) { f.goTo(f.at.Peek() + step) }

// goTo makes the match at the current one, and brings it into view.
func (f *finder) goTo(at int) {
	f.at.Set(at)
	bump(f.moves)
}

// look looks for the text of the field in the rows of a stream, and tells the
// stream what its texts and its rows mark. It returns every match.
func (f *finder) look(v *streamView) *ui.Memo[[]findHit] {
	texts := newFindTexts()
	hits := ui.NewMemoFunc(func() []findHit {
		if !f.open.Get() {
			clear(texts.replies)
			clear(texts.recaps)
			return nil
		}
		return texts.hits(v.index.Get().rows, findSpot{query: f.query.Get(), words: f.words.Get()}, lookDetail.value(f.prefs.Get()))
	}, nil)
	v.mark = ui.NewMemo(func() string { return markedRow(hits.Get(), f.at.Get()) })
	v.spot = ui.NewMemo(func() findSpot {
		return findSpotOf(hits.Get(), f.at.Get(), findSpot{query: f.query.Get(), words: f.words.Get()})
	})
	return hits
}

// follow brings the current match into view each time it moves: it
// opens the fold that holds it and scrolls to its row. A conversation that
// opens while the field is open stays where it opens, unless a move waits
// that no view has shown yet.
func (f *finder) follow(v *streamView, hits *ui.Memo[[]findHit]) {
	ui.Watch(func() int { return targetHit(hits.Get(), f.target.Get(), v.cv.id) }, func(at, _ int) {
		if at < 0 {
			return
		}
		f.target.Set(findTarget{})
		f.goTo(at)
	})
	ui.Watch(f.open.Get, func(open, _ bool) {
		if !open {
			v.found.Set(foundRow{})
		}
	})
	ui.Watch(f.moves.Get, func(moves, _ int) {
		if moves == f.shown {
			return
		}
		f.shown = moves
		hit, ok := currentHit(hits.Peek(), f.at.Peek())
		if !ok {
			v.found.Set(foundRow{move: moves})
			return
		}
		f.revealHit(v, hit, moves)
	})
}

// revealHit brings a match into view: it opens the fold that holds it and
// scrolls to its row.
func (f *finder) revealHit(v *streamView, hit findHit, moves int) {
	if hit.folded {
		v.cv.open.Add(hit.row)
	}
	// Mount the exchange first. Markdown reveals the word itself,
	// so centering its entire row would scroll straight past it.
	ix := v.index.Peek()
	at, _ := ix.exchangeOf(hit.row)
	if hit.markdown {
		if _, made := v.made[ix.messages[at]]; !made {
			v.list.ScrollTo(at, 0)
		}
		// [WORKAROUND] MyGo reveals a changed ordinal only. Release it between moves, and let folded work open before revealing it.
		var wait time.Duration
		if hit.folded {
			wait = foldTime
		}
		f.revealAfter(v, wait, foundRow{move: moves})
		return
	}
	v.list.ScrollTo(at, 0)
	target := foundRow{key: hit.row, item: hit.item, move: moves}
	if hit.folded {
		f.revealAfter(v, foldTime, target)
		return
	}
	v.found.Set(target)
}

// revealAfter sets v.found to target after wait if Find is still open at target.move.
func (f *finder) revealAfter(v *streamView, wait time.Duration, target foundRow) {
	ui.OnCleanup(ui.Current().After(wait, func() {
		if f.open.Peek() && f.moves.Peek() == target.move {
			v.found.Set(target)
		}
	}))
}

// foundRow records the find move. A reply reveals its own match and
// leaves key empty so the stream does not center the row too. When item names
// a tool line inside a work fold, that tool line scrolls into view instead of
// centering the entire work block.
type foundRow struct {
	key  string
	item string
	move int
}
