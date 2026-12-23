package window

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// findHit is one match of the find field: the row of the stream that holds
// it, the fold that row opens to show it ("" for none), and the item.
type findHit struct {
	row        int
	fold, item string
	whole      bool // mark the row when there is no visible word
	markdown   bool // the renderer reveals the word within the row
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

// needles is what spot matches: each of its words when words, and the whole
// of it otherwise.
func (s findSpot) needles() []string {
	if s.words {
		return contract.SearchWords(s.query)
	}
	return []string{s.query}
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

// replyIndex keeps the visible text of finished replies while Find is open.
// A keystroke or a streaming update need not parse the whole history again.
type replyIndex map[string]string

// hits lists every match of the query in the rows, in order: each time
// the text of a message, a reply or a tool call's line holds one, matched
// as plain text with no regard to case, as markedRuns marks them.
func (replies replyIndex) hits(rows []streamRow, spot findSpot) []findHit {
	if spot.query == "" {
		return nil
	}
	needles := spot.needles()
	var hits []findHit
	for i, r := range rows {
		items, fold := r.work, ""
		if r.item != nil {
			items = []*timeline.Item{r.item}
		} else if r.folds() {
			fold = r.key()
		}
		for _, it := range items {
			n, hit := spot.matches(it, replies.text(it), needles)
			hit.row, hit.fold = i, fold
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
func (s findSpot) matches(it *timeline.Item, text string, needles []string) (int, findHit) {
	n := len(matchPlaces([]rune(strings.ToLower(text)), needles))
	if n == 0 && s.words && isText(it) {
		source := strings.ToLower(it.Text)
		if slices.ContainsFunc(needles, func(word string) bool { return strings.Contains(source, word) }) {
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
// shows it.
func (replies replyIndex) text(it *timeline.Item) string {
	switch it.Kind {
	case timeline.ItemUser:
		return written(it.Text, byLabel(handedOf(it)))
	case timeline.ItemReply:
		if text, ok := replies[it.Text]; ok {
			return text
		}
		text := replyText(it.Text)
		if !it.Streaming {
			replies[it.Text] = text
		}
		return text
	case timeline.ItemNotice:
		return it.Text
	case timeline.ItemTool:
		return toolDrawn(it.Tool)
	}
	return ""
}

// toolDrawn is the text a tool call's line draws, which is all the find
// field looks in: the target, led by the tool's name for a tool with no icon,
// since the icon of the others is no text.
func toolDrawn(t *timeline.ToolCall) string { return toolLead(t) + t.Summary }

// toolLead is the text a tool call's line draws before its target: the name
// of a tool with no icon and a space, and nothing for any other.
func toolLead(t *timeline.ToolCall) string {
	if _, known := toolIcons[t.ToolID]; known {
		return ""
	}
	return toolVerb(t) + " "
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
func markedRow(ix streamIndex, hits []findHit, at int) string {
	hit, ok := currentHit(hits, at)
	if !ok || !hit.whole {
		return ""
	}
	return ix.rows[hit.row].key()
}

// move moves the current match by step, and brings it into view.
func (f *finder) move(step int) { f.goTo(f.at.Peek() + step) }

// goTo makes the match at the current one, and brings it into view.
func (f *finder) goTo(at int) {
	f.at.Set(at)
	f.moves.Set(f.moves.Peek() + 1)
}

// look looks for the text of the field in the rows of a stream, and tells the
// stream what its texts and its rows mark. It returns every match.
func (f *finder) look(v *streamView) *ui.Memo[[]findHit] {
	replies := replyIndex{}
	hits := ui.NewMemoFunc(func() []findHit {
		if !f.open.Get() {
			clear(replies)
			return nil
		}
		return replies.hits(v.index.Get().rows, findSpot{query: f.query.Get(), words: f.words.Get()})
	}, nil)
	v.mark = ui.NewMemo(func() string { return markedRow(v.index.Get(), hits.Get(), f.at.Get()) })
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
		v.revealHit(hit, moves)
	})
}

// revealHit brings a match into view: it opens the fold that holds it and
// scrolls to its row.
func (v *streamView) revealHit(hit findHit, moves int) {
	ix := v.index.Peek()
	if hit.fold != "" {
		v.cv.open.Add(hit.fold)
	}
	// Mount the exchange first. Markdown reveals the word itself,
	// so centering its entire row would scroll straight past it.
	at := ix.in[hit.row]
	if hit.markdown {
		if _, made := v.made[ix.messages[at]]; !made {
			v.list.ScrollTo(at, 0)
		}
		// [WORKAROUND] MyGo reveals a changed ordinal only. Release it
		// between moves, and let folded work open before revealing it.
		var wait time.Duration
		if hit.fold != "" {
			wait = foldTime
		}
		ui.OnCleanup(ui.Current().After(wait, func() { v.found.Set(foundRow{move: moves}) }))
		return
	}
	key := ix.rows[hit.row].key()
	v.list.ScrollTo(at, 0)
	v.found.Set(foundRow{key: key, move: moves})
}

// foundRow records the find move. A reply reveals its own match and
// leaves key empty so the stream does not center the row too.
type foundRow struct {
	key  string
	move int
}
