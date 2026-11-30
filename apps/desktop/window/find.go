package window

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// The sizes of the find field, in points.
const (
	// findWidth is the width of the field's text, and findInset the room
	// between the field and the corner of the conversation.
	findWidth = 200
	findInset = 12
)

// finder is the find field of the conversation: whether it shows, what it
// looks for, and which match is current.
type finder struct {
	open  bool
	query string
	at    int
	field ui.Handle
	// moved says the current match changed and is yet to scroll into view.
	moved bool
}

// findHit is one match of the find field: the row of the stream that holds
// it, and the fold that row opens to show it ("" for none).
type findHit struct {
	row  int
	fold string
}

// openFind shows the find field and gives it the focus.
func (a *App) openFind() {
	a.find.open, a.find.moved = true, true
	a.find.field.Focus()
}

// closeFind hides the find field and gives the composer the focus.
func (a *App) closeFind() {
	a.find = finder{}
	a.composer.Focus()
}

// findHits lists every match of the query in the rows, in order: each time
// the text of a message, a reply or a tool call's line holds it, matched
// as plain text with no regard to case.
func findHits(rows []streamRow, query string) []findHit {
	query = strings.ToLower(query)
	if query == "" {
		return nil
	}
	var hits []findHit
	for i, r := range rows {
		items, fold := r.work, ""
		if r.item != nil {
			items = []*timeline.Item{r.item}
		} else if len(r.work) > 1 || r.live {
			fold = r.key()
		}
		for _, it := range items {
			for range strings.Count(strings.ToLower(findText(it)), query) {
				hits = append(hits, findHit{row: i, fold: fold})
			}
		}
	}
	return hits
}

// findText is the text of an item the find field looks in.
func findText(it *timeline.Item) string {
	switch it.Kind {
	case timeline.ItemUser, timeline.ItemReply, timeline.ItemNotice:
		return it.Text
	case timeline.ItemTool:
		return toolVerb(it.Tool) + " " + it.Tool.Summary
	}
	return ""
}

// findRow is the row of the current match, or -1, after it brought a match
// that moved into view: it opens the fold that holds it and scrolls to it.
func (a *App) findRow(cv *conversation, hits []findHit) int {
	if !a.find.open || len(hits) == 0 {
		return -1
	}
	a.find.at = (a.find.at%len(hits) + len(hits)) % len(hits)
	hit := hits[a.find.at]
	if a.find.moved {
		a.find.moved = false
		if hit.fold != "" {
			cv.open[hit.fold] = true
		}
		cv.list.ScrollTo(hit.row, ui.Center)
	}
	return hit.row
}

// findMark gives the row of the current match the ground of a selected row,
// reaching past its edges so that its text does not move.
func (a *App) findMark(row ui.Element) {
	row.Background(a.look.fill2).Radius(radiusControl).Margin(-gapTight, -gapLoose).Padding(gapTight, gapLoose)
}

// findBar builds the find field, floating at the upper right of the
// conversation: what it looks for, the count of the matches, and Close.
// Enter goes to the next match, Shift+Enter to the one before, and Escape
// closes it.
func (a *App) findBar(c *ui.Context, count int) {
	if !a.find.open {
		return
	}
	bar := ui.Row(c.Key("find")).Absolute().Top(findInset).Right(findInset).Height(controlHeight + gapTight).
		PaddingX(padControl).Gap(gapTight)
	a.floating(bar, radiusControl)
	bar.Children(func() {
		field := ui.TextInputBase(c.Key("find-field"), &a.find.query).Bind(&a.find.field).Width(findWidth).
			FontSize(sizeUI).Placeholder("Find in the conversation").OnTextKey(a.findKey)
		if field.Changed() {
			a.find.at, a.find.moved = 0, true
		}
		if a.find.query != "" {
			a.label(c, findCount(a.find.at, count)).FontFeatures("tnum").Shrink(0)
		}
		if a.iconButton(c, "find-close", iconClose, "Close").Size(controlHeight-gapTight, controlHeight-gapTight).Clicked() {
			a.closeFind()
		}
	})
}

// findCount says which match is current, of how many.
func findCount(at, count int) string {
	if count == 0 {
		return "No matches"
	}
	return fmt.Sprintf("%d of %d", at%count+1, count)
}

// findKey takes the keys of the find field: Enter and Shift+Enter move
// between the matches, and Escape closes the field.
func (a *App) findKey(k ui.TextKey) bool {
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		a.find.at++
	case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
		a.find.at--
	case k.Key == ui.KeyEscape && k.Mods == 0:
		a.closeFind()
		return true
	default:
		return false
	}
	a.find.moved = true
	return true
}
