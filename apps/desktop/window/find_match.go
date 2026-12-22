package window

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"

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

// findSpotOf is the spot of the current match at among hits, for query.
func findSpotOf(hits []findHit, at int, query string) findSpot {
	if len(hits) == 0 {
		return findSpot{}
	}
	i := wrapAt(at, len(hits))
	nth := 0
	for _, h := range hits[:i] {
		if h.item == hits[i].item {
			nth++
		}
	}
	return findSpot{query: query, item: hits[i].item, nth: nth}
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

// replyText indexes the words MyGo draws even for replies outside the
// virtual list. Keep neighboring paragraphs and table cells separate.
func replyText(source string) string {
	doc := parser.Parse(source)
	var text strings.Builder
	for i := 1; i < doc.Len(); i++ {
		switch doc.Block(i).Kind {
		case parser.Paragraph, parser.Heading, parser.TableCell:
			text.WriteString(parser.PlainText(doc.Inlines(i)))
			text.WriteByte('\n')
		case parser.CodeBlock, parser.HTMLBlock, parser.MathBlock:
			text.WriteString(doc.Lines(i))
		}
	}
	return text.String()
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
	if !ok || !hit.whole || hit.row >= len(ix.rows) {
		return ""
	}
	return ix.rows[hit.row].key()
}

// moveFind moves the current match by step, and brings it into view.
func (a *App) moveFind(step int) {
	a.find.at.Set(a.find.at.Peek() + step)
	a.find.moves.Set(a.find.moves.Peek() + 1)
}

// findFollow brings the current match into view each time it moves: it
// opens the fold that holds it and scrolls to its row. A conversation that
// opens while the field is open stays where it opens, unless a move waits
// that no view has shown yet.
func (a *App) findFollow(cv *conversation, index *ui.Memo[streamIndex], hits *ui.Memo[[]findHit]) {
	ui.Watch(func() int { return targetHit(hits.Get(), a.find.target.Get(), cv.id) }, func(at, _ int) {
		if at < 0 {
			return
		}
		a.find.target.Set(findTarget{})
		a.find.at.Set(at)
		a.find.moves.Set(a.find.moves.Peek() + 1)
	})
	ui.Watch(a.find.moves.Get, func(moves, _ int) {
		if moves == a.find.shown {
			return
		}
		a.find.shown = moves
		hit, ok := currentHit(hits.Peek(), a.find.at.Peek())
		if !ok {
			cv.found.Set(foundRow{move: moves})
			return
		}
		cv.revealHit(index.Peek(), hit, moves)
	})
}

func (cv *conversation) revealHit(ix streamIndex, hit findHit, moves int) {
	if hit.fold != "" {
		cv.open.Add(hit.fold)
	}
	// Mount the exchange first. Markdown reveals the word itself,
	// so centering its entire row would scroll straight past it.
	at := ix.in[hit.row]
	if hit.markdown {
		if _, made := cv.stands.made[ix.messages[at]]; !made {
			cv.list.ScrollTo(at, 0)
		}
		// [WORKAROUND] MyGo reveals a changed ordinal only. Release it
		// between moves, and let folded work open before revealing it.
		var wait time.Duration
		if hit.fold != "" {
			wait = foldTime
		}
		ui.OnCleanup(ui.Current().After(wait, func() { cv.found.Set(foundRow{move: moves}) }))
		return
	}
	key := ix.rows[hit.row].key()
	cv.list.ScrollTo(at, 0)
	cv.found.Set(foundRow{key: key, move: moves})
}

// foundRow records the find move. A reply reveals its own match and
// leaves key empty so the stream does not center the row too.
type foundRow struct {
	key  string
	move int
}
