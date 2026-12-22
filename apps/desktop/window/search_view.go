package window

import (
	"fmt"

	"github.com/egoist/mygo/style"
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

// view builds the search in the conversation's place, in its column:
// the field, the buttons that sort and filter what was found, a line that
// says what was found, and each conversation found with the sentences that
// hold the text.
func (s *searching) view() {
	s.clock = ui.Current()
	ui.OnCleanup(s.wait)
	pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(columnWidth), style.Margin(0, style.AutoMargin), style.Padding(gapLoose, contextPad, contextPad, contextPad), style.Gap(searchGap)).Children(func() {
			ui.Row().Style(style.Gap(gapLoose)).Children(func() {
				s.textField()
				s.a.iconButton("close-search", iconClose, "Close").OnClick(s.close)
			})
			s.pills()
			s.summary()
			ui.Dynamic(func() {
				text := s.found.Get().text
				for _, f := range s.foundShown() {
					s.entry(f, text)
				}
			})
		})
	})
}

// textField builds the field the person types the text in. Enter opens
// what was found first.
func (s *searching) textField() {
	ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(searchFieldHeight), style.Padding(0, padControl), style.Gap(gapLoose), style.Radius(radiusControl), style.Background(s.a.look.fill), style.TextColor(s.a.look.text2)).Children(func() {
		ui.Icon(iconSearch).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
		ui.TextInputBase(s.text).Placeholder("Search the conversations").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					s.openFirst()
					return true
				}
				return false
			}).
			OnChange(s.typed).
			Key("search-field").Label("Search").Ref(&s.field).AutoFocus().
			Style(style.Grow(1), style.MinWidth(0), style.FontSize(sizeUI), style.TextColor(s.a.look.text), style.PlaceholderColor(s.a.look.muted))
	})
}

// summary builds the quiet line under the field: how much a search
// found, or why it could not look, and nothing before one is made, since the
// field's placeholder says what it looks in.
func (s *searching) summary() {
	ui.Text(func() string { return summaryOf(s.found.Get(), s.foundShown(), len(s.foundListed())) }).
		Style(style.FontSize(sizeCaption), style.Padding(0, padControl), style.TextColor(func() style.Color {
			if s.found.Get().failed != "" {
				return s.a.look.bad
			}
			return s.a.look.muted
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

// entry builds one conversation found: its title, which opens it at its
// first match, its age and its place, and the sentences that hold text,
// each after the icon of who said it, and each of which opens the
// conversation there.
func (s *searching) entry(f contract.SessionFound, text string) {
	first := ""
	if len(f.Matches) > 0 {
		first = f.Matches[0].Item
	}
	ui.Column().Key("found-" + f.Session.ID).Style(style.Padding(gapLoose, 0, gapTight, 0)).Children(func() {
		ui.ButtonBase().Key("found-title").Label(titleOf(f.Session)).
			Style(style.Align(style.Start), style.Gap(gapLoose), style.Padding(gapTight, padControl), style.Radius(radiusControl), style.Justify(style.Start), ground).
			OnClick(func() { s.openFound(f.Session.ID, first) }).
			Children(func() {
				s.entryIcon(iconChat, s.a.look.text2)
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Row().Style(style.Gap(gapLoose)).Children(func() {
						s.marked(titleOf(f.Session), text).Style(style.FontSize(sizeUI), style.FontWeight(weightMedium), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						ui.Text(age(s.a.cfg.Now().Sub(f.Session.UpdatedAt))).Style(style.FontSize(sizeCaption), style.TextColor(s.a.look.muted), style.NoShrink(true), style.FontFeatures("tnum"))
					})
					s.entryPlace(f.Session)
				})
			})
		for _, m := range f.Matches {
			ui.ButtonBase().Key("found-"+m.Item).Label(m.Text).
				Style(style.Align(style.Start), style.Gap(gapLoose), style.Padding(gapTight, padControl), style.Radius(radiusControl), style.Justify(style.Start), ground).
				OnClick(func() { s.openFound(f.Session.ID, m.Item) }).
				Children(func() {
					s.entryIcon(saidIcon(m.By), s.a.look.muted)
					s.marked(m.Text, text).Style(style.Grow(1), style.MinWidth(0), style.FontSize(sizeUI), style.TextColor(s.a.look.text2), style.MaxLines(2))
				})
		}
		if more := f.Count - len(f.Matches); more > 0 && len(f.Matches) > 0 {
			ui.Row().Style(style.Gap(gapTight), style.Align(style.Center), style.Padding(0, padControl, 0, padControl+iconSize+gapLoose), style.TextColor(s.a.look.muted)).Children(func() {
				ui.Icon(iconPlus).Style(style.Width(placeIconSize-1), style.Height(placeIconSize-1), style.NoShrink(true))
				ui.Text(fmt.Sprintf("%d more", more)).Style(style.FontSize(sizeCaption))
			})
		}
	})
}

// entryIcon builds the icon at the start of a row of what was found, in ink,
// lined up with the first line of the row's text, or with svg nil the room of
// one, so that the text of every row starts at one place.
func (s *searching) entryIcon(svg *ui.SVG, ink style.Color) {
	slot := style.Of(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true), style.AlignSelf(style.Start), style.Margin(1, 0, 0, 0))
	if svg == nil {
		ui.Box().Style(slot)
		return
	}
	ui.Icon(svg).Style(slot, style.TextColor(ink))
}

// entryPlace builds the line under a title: the icon and the name of the
// Workspace or the folder the conversation works in.
func (s *searching) entryPlace(info contract.SessionInfo) {
	dir := info.Workspace
	ui.Row().Style(style.Gap(gapTight), style.Align(style.Center), style.TextColor(s.a.look.muted)).Children(func() {
		ui.Icon(s.a.placeIcon(dir)).Style(style.Width(placeIconSize), style.Height(placeIconSize), style.NoShrink(true))
		ui.Text(s.a.placeNameOf(dir)).Style(style.FontSize(sizeCaption), style.SingleLine(true), style.MinWidth(0))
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
func (s *searching) marked(text, find string) ui.Element {
	runs := markedRuns(text, contract.SearchWords(find)...)
	spans := make([]ui.Span, len(runs))
	for i, r := range runs {
		spans[i] = ui.Span{Text: r.text}
		if r.marked {
			spans[i].Style = style.Of(style.TextColor(s.a.look.text), style.FontWeight(markWeight), style.Background(s.a.look.fill2), style.Radius(markRadius), style.Padding(0, markPad))
		}
	}
	return ui.Spans(spans)
}
