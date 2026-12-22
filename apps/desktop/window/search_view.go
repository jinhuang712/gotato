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
	// placeIconSize is the size of the icon of a place, which stands in a
	// caption.
	placeIconSize = 13
)

// markWeight is the weight of a place that holds the text: a step heavier
// than a title.
const markWeight = weightMedium + 100

// searchView builds the search in the conversation's place, in its column:
// the field, the buttons that sort and filter what was found, a line that
// says what was found, and each conversation found with the sentences that
// hold the text.
func (a *App) searchView() {
	a.search.clock = ui.Current()
	ui.OnCleanup(a.search.wait)
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(gapLoose, contextPad, contextPad, contextPad), s.Gap(searchGap)).Children(func() {
			ui.Row().Style(s.Gap(gapLoose)).Children(func() {
				a.searchField()
				a.iconButton("close-search", iconClose, "Close").OnClick(a.closeSearch)
			})
			a.searchPills()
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

// searchSummary builds the quiet line under the field: how much a search
// found, or why it could not look, and nothing before one is made, since the
// field's placeholder says what it looks in.
func (a *App) searchSummary() {
	ui.Text(func() string { return summaryOf(a.search.found.Get(), a.foundShown(), len(a.foundListed())) }).
		Style(s.FontSize(sizeCaption), s.Padding(0, padControl), s.TextColor(func() s.Color {
			if a.search.found.Get().failed != "" {
				return a.look.bad
			}
			return a.look.muted
		}))
}

// summaryOf says what a search found: listed conversations, of which the
// filters leave shown.
func summaryOf(found searchFound, shown []contract.SessionFound, listed int) string {
	switch {
	case found.failed != "":
		return found.failed
	case found.text == "":
		return ""
	case listed == 0:
		return fmt.Sprintf(noneSaid[found.by], found.text)
	case len(shown) == 0:
		return fmt.Sprintf("The filters hide the %s found.", plural(listed, "conversation"))
	}
	matches := 0
	for _, f := range shown {
		matches += f.Count
	}
	line := plural(len(shown), "conversation") + ", " + plural(matches, "match")
	if hidden := listed - len(shown); hidden > 0 {
		line += fmt.Sprintf("; the filters hide %d more", hidden)
	}
	return line
}

// noneSaid says that no conversation holds a text, said by the one each
// key names.
var noneSaid = map[string]string{
	"":                    "No conversation holds “%s”.",
	contract.SaidByPerson: "You said “%s” in no conversation.",
	contract.SaidByAgent:  "The Agent said “%s” in no conversation.",
}

// plural writes n things, with "es" after a word that ends in "ch" or
// "ss".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	if end := word[len(word)-2:]; end == "ch" || end == "ss" {
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// foundEntry builds one conversation found: its title, which opens it at its
// first match, its age and its place, and the sentences that hold text,
// each after the icon of who said it, and each of which opens the
// conversation there.
func (a *App) foundEntry(f contract.SessionFound, text string) {
	first := ""
	if len(f.Matches) > 0 {
		first = f.Matches[0].Item
	}
	ui.Column().Key("found-"+f.Session.ID).Style(s.Padding(gapLoose, 0, gapTight, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(a.look.line)).Children(func() {
		ui.ButtonBase().Key("found-title").Label(titleOf(f.Session)).
			Style(s.Align(s.Start), s.Gap(gapLoose), s.Padding(gapTight, padControl), s.Radius(radiusControl), s.Justify(s.Start), ground).
			OnClick(func() { a.openFound(f.Session.ID, first) }).
			Children(func() {
				a.foundIcon(iconChat, a.look.text2)
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Row().Style(s.Gap(gapLoose)).Children(func() {
						a.marked(titleOf(f.Session), text).Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						ui.Text(age(a.cfg.Now().Sub(f.Session.UpdatedAt))).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.NoShrink(true), s.FontFeatures("tnum"))
					})
					a.foundPlace(f.Session)
				})
			})
		for _, m := range f.Matches {
			ui.ButtonBase().Key("found-"+m.Item).Label(m.Text).
				Style(s.Align(s.Start), s.Gap(gapLoose), s.Padding(gapTight, padControl), s.Radius(radiusControl), s.Justify(s.Start), ground).
				OnClick(func() { a.openFound(f.Session.ID, m.Item) }).
				Children(func() {
					a.foundIcon(saidIcon(m.By), a.look.muted)
					a.marked(m.Text, text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(sizeUI), s.TextColor(a.look.text2), s.MaxLines(2))
				})
		}
		if more := f.Count - len(f.Matches); more > 0 && len(f.Matches) > 0 {
			ui.Row().Style(s.Gap(gapTight), s.Align(s.Center), s.Padding(0, padControl, 0, padControl+iconSize+gapLoose), s.TextColor(a.look.muted)).Children(func() {
				ui.Icon(iconPlus).Style(s.Width(placeIconSize-1), s.Height(placeIconSize-1), s.NoShrink(true))
				ui.Text(fmt.Sprintf("%d more", more)).Style(s.FontSize(sizeCaption))
			})
		}
	})
}

// foundIcon builds the icon at the start of a row of what was found, in ink,
// lined up with the first line of the row's text, or with svg nil the room of
// one, so that the text of every row starts at one place.
func (a *App) foundIcon(svg *ui.SVG, ink s.Color) {
	slot := s.Of(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.AlignSelf(s.Start), s.Margin(1, 0, 0, 0))
	if svg == nil {
		ui.Box().Style(slot)
		return
	}
	ui.Icon(svg).Style(slot, s.TextColor(ink))
}

// foundPlace builds the line under a title: the icon and the name of the
// Workspace or the folder the conversation works in.
func (a *App) foundPlace(info contract.SessionInfo) {
	dir := info.Workspace
	ui.Row().Style(s.Gap(gapTight), s.Align(s.Center), s.TextColor(a.look.muted)).Children(func() {
		ui.Icon(a.placeIcon(dir)).Style(s.Width(placeIconSize), s.Height(placeIconSize), s.NoShrink(true))
		ui.Text(a.placeNameOf(dir)).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.MinWidth(0))
	})
}

// placeIcon is the icon of a named Workspace when dir is one, of a folder, or
// of none when dir is "".
func (a *App) placeIcon(dir string) *ui.SVG {
	if dir == "" {
		return iconNoFolder
	}
	if _, ok := a.spaceByDir(dir); ok {
		return iconWorkspace
	}
	return iconFolder
}

// saidIcon is the icon of who said a text a search found: the person's, and
// none for the Agent, whose text is told apart by having none, as a reply is
// told apart from a message in the conversation by where it stands.
func saidIcon(by string) *ui.SVG {
	if by == contract.SaidByPerson {
		return iconYou
	}
	return nil
}

// marked builds text with each place that holds a word of find marked: in the text's
// own color, a little heavier, on the ground of a selected row.
func (a *App) marked(text, find string) ui.Element {
	runs := markedRuns(text, contract.SearchWords(find)...)
	spans := make([]ui.Span, len(runs))
	for i, r := range runs {
		spans[i] = ui.Span{Text: r.text}
		if r.marked {
			spans[i].Style = s.Of(s.TextColor(a.look.text), s.FontWeight(markWeight), s.Background(a.look.fill2), s.Radius(markRadius), s.Padding(0, markPad))
		}
	}
	return ui.Spans(spans)
}
