package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the search view, in points.
const (
	// searchFieldHeight is the height of the field, and searchGap the room
	// between the conversations found.
	searchFieldHeight = 36
	searchGap         = 6
	// markRadius rounds the ground of a place that holds the text, and
	// markPad pads it at the sides.
	markRadius = 3
	markPad    = 1
)

// markWeight is the weight of a place that holds the text: a step heavier
// than a title.
const markWeight = weightMedium + 100

// searchView builds the search in the conversation's place, in its column:
// the field, a line that says what was found, and each conversation found
// with the sentences that hold the text.
func (a *App) searchView() {
	a.search.clock = ui.Current()
	ui.OnCleanup(a.search.wait)
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(gapLoose, contextPad, contextPad, contextPad), s.Gap(searchGap)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose)).Children(func() {
				a.searchField()
				a.iconButton("close-search", iconClose, "Close").OnClick(a.closeSearch)
			})
			a.searchSummary()
			ui.Dynamic(func() {
				text := a.search.found.Get().text
				for _, f := range a.foundShown() {
					a.foundEntry(f, text)
				}
			})
		})
	})
}

// searchField builds the field the person types the text in. Enter opens
// what was found first.
func (a *App) searchField() {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(searchFieldHeight), s.Padding(0, padControl), s.Gap(gapLoose), s.Radius(radiusControl), s.Background(a.look.fill), s.TextColor(a.look.text2)).Children(func() {
		ui.Icon(iconSearch).Style(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
		ui.TextInputBase(a.search.text).Placeholder("Search the conversations").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					a.openFirst()
					return true
				}
				return false
			}).
			OnChange(a.searchTyped).
			Key("search-field").Label("Search").Ref(&a.search.field).AutoFocus().
			Style(s.Grow(1), s.MinWidth(0), s.FontSize(sizeUI), s.TextColor(a.look.text), s.PlaceholderColor(a.look.muted))
	})
}

// searchSummary builds the quiet line under the field: what a search looks
// in before one is made, how much it found, or why it could not look.
func (a *App) searchSummary() {
	ui.Text(func() string { return summaryOf(a.search.found.Get(), a.foundShown()) }).
		Style(s.FontSize(sizeCaption), s.Padding(0, padControl), s.TextColor(func() s.Color {
			if a.search.found.Get().failed != "" {
				return a.look.bad
			}
			return a.look.muted
		}))
}

// summaryOf says what a search found, of which shown are listed.
func summaryOf(found searchFound, shown []contract.SessionFound) string {
	switch {
	case found.failed != "":
		return found.failed
	case found.text == "":
		return "Finds a conversation by its title, or by what you or the Agent said in it."
	case len(shown) == 0:
		return fmt.Sprintf("No conversation holds “%s”.", found.text)
	}
	matches := 0
	for _, f := range shown {
		matches += f.Count
	}
	return plural(len(shown), "conversation") + ", " + plural(matches, "match")
}

// plural writes n things, with "es" after a word that ends in "ch".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if word[len(word)-2:] == "ch" {
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// foundEntry builds one conversation found: its title, which opens it at its
// first match, its age and its place, and the sentences that hold text,
// each of which opens the conversation there.
func (a *App) foundEntry(f contract.SessionFound, text string) {
	first := ""
	if len(f.Matches) > 0 {
		first = f.Matches[0].Item
	}
	ui.Column().Key("found-"+f.Session.ID).Style(s.Padding(gapLoose, 0, gapTight, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(a.look.line)).Children(func() {
		ui.ButtonBase().Key("found-title").Label(titleOf(f.Session)).
			Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(gapTight, padControl), s.Radius(radiusControl), ground).
			OnClick(func() { a.openFound(f.Session.ID, first) }).
			Children(func() {
				ui.Row().Style(s.Gap(gapLoose)).Children(func() {
					a.marked(titleOf(f.Session), text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					ui.Text(age(a.cfg.Now().Sub(f.Session.UpdatedAt))).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.NoShrink(true), s.FontFeatures("tnum"))
				})
				ui.Text(a.placeName(f.Session)).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
			})
		for _, m := range f.Matches {
			ui.ButtonBase().Key("found-"+m.Item).Label(m.Text).
				Style(s.Padding(gapTight, padControl), s.Radius(radiusControl), s.Justify(s.Start), ground).
				OnClick(func() { a.openFound(f.Session.ID, m.Item) }).
				Children(func() {
					a.marked(m.Text, text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(sizeUI), s.TextColor(a.look.text2), s.MaxLines(2))
				})
		}
		if more := f.Count - len(f.Matches); more > 0 && len(f.Matches) > 0 {
			ui.Text(fmt.Sprintf("%d more", more)).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.Padding(0, padControl))
		}
	})
}

// marked builds text with each place that holds find marked: in the text's
// own color, a little heavier, on the ground of a selected row.
func (a *App) marked(text, find string) ui.Element {
	runs := markedRuns(text, find)
	spans := make([]ui.Span, len(runs))
	for i, r := range runs {
		spans[i] = ui.Span{Text: r.text}
		if r.marked {
			spans[i].Style = s.Of(s.TextColor(a.look.text), s.FontWeight(markWeight), s.Background(a.look.fill2), s.Radius(markRadius), s.Padding(0, markPad))
		}
	}
	return ui.Spans(spans)
}

// placeName is the name of the named Workspace a conversation works in, or
// of its folder.
func (a *App) placeName(info contract.SessionInfo) string {
	if w, ok := a.spaceByDir(info.Workspace); ok {
		return w.Name
	}
	return folderBase(folderOf(info, a.cfg.Home), a.cfg.Home)
}
