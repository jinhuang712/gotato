package window

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the find field, in points.
const (
	// findWidth is the width of the field's text, and findInset the room
	// between the field and the corner of the conversation.
	findWidth = 200
	findInset = 12
)

// finder is the find field of the conversation: whether it shows, what it
// looks for, and which match is current, counted from the first and
// wrapping around both ends.
type finder struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	// words says the field looks for each word of its text apart, as the
	// search that opened the conversation did, until the person types.
	words *ui.Signal[bool]
	at    *ui.Signal[int]
	// moves counts the times the current match changed, each of which
	// brings it into view, and shown is the count of them a view brought
	// into view already.
	moves *ui.Signal[int]
	shown int
	// field is the field, while it shows.
	field ui.Element
	// target is the item of a conversation whose match the field is to go
	// to once that conversation is read, as a search found it.
	target *ui.Signal[findTarget]
}

// findTarget is an item of a conversation, by the IDs of both; the zero one
// is none.
type findTarget struct {
	session, item string
}

// newFinder returns a find field that is closed.
func newFinder() finder {
	return finder{open: ui.NewSignal(false), query: ui.NewSignal(""), words: ui.NewSignal(false), at: ui.NewSignal(0), moves: ui.NewSignal(0), target: ui.NewSignal(findTarget{})}
}

// findHit is one match of the find field: the row of the stream that holds
// it, the fold that row opens to show it ("" for none), the item, and
// whether the item marks the match in its own text, as the person's
// message and a tool call's line do; the row of another is marked whole.
type findHit struct {
	row        int
	fold, item string
	marks      bool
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

// needles is what the find field matches now. A binding that calls it
// follows the field.
func (f *finder) needles() []string {
	return findSpot{query: f.query.Get(), words: f.words.Get()}.needles()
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

// foundRun is a run of a text the find field looks in: a match when marked,
// and its current match when now.
type foundRun struct {
	text        string
	marked, now bool
}

// foundRuns cuts text of the item id into runs, marking each match of spot
// and its current one. before is the text of the item that comes before it,
// whose matches count first.
func foundRuns(spot findSpot, id, before, text string) []foundRun {
	if spot.query == "" {
		return []foundRun{{text: text}}
	}
	needles := spot.needles()
	runs := markedRuns(text, needles...)
	out := make([]foundRun, len(runs))
	nth := len(matchPlaces([]rune(strings.ToLower(before)), needles))
	for i, r := range runs {
		out[i] = foundRun{text: r.text, marked: r.marked}
		if r.marked {
			out[i].now = spot.item == id && spot.nth == nth
			nth++
		}
	}
	return out
}

// foundSpans is text of the item id with each match of the find field
// marked, the current one more strongly, as foundRuns cuts it. With
// nothing to find, it is text alone. A binding that calls it follows the
// field.
func (a *App) foundSpans(cv *conversation, id, before, text string) []ui.Span {
	spot := findSpot{}
	if cv.spot != nil {
		spot = cv.spot.Get()
	}
	runs := foundRuns(spot, id, before, text)
	spans := make([]ui.Span, len(runs))
	for i, r := range runs {
		spans[i] = ui.Span{Text: r.text}
		switch {
		case r.now:
			spans[i].Style = s.Of(s.Background(a.look.foundNow), s.Radius(markRadius))
		case r.marked:
			spans[i].Style = s.Of(s.Background(a.look.found), s.Radius(markRadius))
		}
	}
	return spans
}

// openFind shows the find field and gives it the focus.
func (a *App) openFind() {
	a.find.open.Set(true)
	a.moveFind(0)
	if a.find.field.Valid() {
		a.find.field.Focus()
	}
}

// closeFind hides the find field and gives the composer the focus.
func (a *App) closeFind() {
	a.find.open.Set(false)
	a.find.query.Set("")
	a.find.words.Set(false)
	a.find.at.Set(0)
	a.find.target.Set(findTarget{})
	a.focusComposer()
}

// moveFind moves the current match by step, and brings it into view.
func (a *App) moveFind(step int) {
	a.find.at.Set(a.find.at.Peek() + step)
	a.find.moves.Set(a.find.moves.Peek() + 1)
}

// findHits lists every match of needles in the rows, in order: each time
// the text of a message, a reply or a tool call's line holds one, matched
// as plain text with no regard to case, as markedRuns marks them.
func findHits(rows []streamRow, needles ...string) []findHit {
	var hits []findHit
	for i, r := range rows {
		items, fold := r.work, ""
		if r.item != nil {
			items = []*timeline.Item{r.item}
		} else if r.folds() {
			fold = r.key()
		}
		for _, it := range items {
			marks := it.Kind == timeline.ItemUser || it.Kind == timeline.ItemTool
			for range matchPlaces([]rune(strings.ToLower(findText(it))), needles) {
				hits = append(hits, findHit{row: i, fold: fold, item: it.ID, marks: marks})
			}
		}
	}
	return hits
}

// targetHit is the index of the first of hits in the item of target, when
// target is an item of the conversation id, and -1 otherwise.
func targetHit(hits []findHit, target findTarget, id string) int {
	if target.session != id || target.item == "" {
		return -1
	}
	return slices.IndexFunc(hits, func(h findHit) bool { return h.item == target.item })
}

// findText is the text of an item the find field looks in, as the item
// shows it.
func findText(it *timeline.Item) string {
	switch it.Kind {
	case timeline.ItemUser:
		return written(it.Text, byLabel(handedOf(it)))
	case timeline.ItemReply, timeline.ItemNotice:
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
	if !ok || hit.marks || hit.row >= len(ix.rows) {
		return ""
	}
	return ix.rows[hit.row].key()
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
			return
		}
		if hit.fold != "" {
			cv.open.Add(hit.fold)
		}
		// The row's exchange is brought into view first, as only what is in
		// view is made; the row then brings itself.
		ix := index.Peek()
		key := ix.rows[hit.row].key()
		cv.list.ScrollTo(ix.in[hit.row], 0)
		cv.found.Set(foundRow{key: key, move: moves})
	})
}

// foundRow is the row of the match the find field went to, and the move that
// went there.
type foundRow struct {
	key  string
	move int
}

// findMarkStyle gives the row of the current match the ground of a selected
// row, reaching past its edges so that its text does not move.
var findMarkStyle = s.Of(s.Background(colors.fill2), s.Radius(radiusControl), s.Margin(-gapTight, -gapLoose), s.Padding(gapTight, gapLoose))

// findBar builds the find field, floating at the upper right of the
// conversation, while it is open: what it looks for, the count of the
// matches, and Close. Enter goes to the next match, Shift+Enter to the one
// before, and Escape closes it.
func (a *App) findBar(hits *ui.Memo[[]findHit]) {
	ui.Show(a.find.open, func() {
		bar := ui.Row().Key("find").Style(s.Position(s.Absolute), s.Top(findInset), s.Right(findInset), s.Height(controlHeight+gapTight), s.Padding(0, padControl, 0, padControl), s.Gap(gapTight))
		a.floating(bar, radiusControl)
		bar.Children(func() {
			ui.TextInputBase(a.find.query).Placeholder("Find in the conversation").OnTextKey(a.findKey).OnChange(func() {
				a.find.target.Set(findTarget{})
				a.find.words.Set(false)
				a.find.at.Set(0)
				a.moveFind(0)
			}).Key("find-field").Ref(&a.find.field).AutoFocus().Style(s.Width(findWidth), s.FontSize(sizeUI))
			ui.Show(func() bool { return a.find.query.Get() != "" }, func() {
				a.labelOf(func() string {
					return findCount(a.find.at.Get(), len(hits.Get()))
				}).Style(s.FontFeatures("tnum"), s.NoShrink(true))
			})
			a.iconButton("find-close", iconClose, "Close").Style(s.Width(controlHeight-gapTight), s.Height(controlHeight-gapTight)).OnClick(a.closeFind)
		})
	})
}

// findCount says which match is current, of how many.
func findCount(at, count int) string {
	if count == 0 {
		return "No matches"
	}
	return fmt.Sprintf("%d of %d", wrapAt(at, count)+1, count)
}

// findKey takes the keys of the find field: Enter and Shift+Enter move
// between the matches, and Escape closes the field.
func (a *App) findKey(k ui.TextKey) bool {
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		a.moveFind(1)
	case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
		a.moveFind(-1)
	case k.Key == ui.KeyEscape && k.Mods == 0:
		a.closeFind()
	default:
		return false
	}
	return true
}
