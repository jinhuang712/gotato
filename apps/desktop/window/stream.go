package window

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the conversation's stream, in points.
const (
	// streamPad is the room over the first row and under the last, and
	// streamGap the room between two rows.
	streamPad = 20
	streamGap = 18
	// bubblePadY and bubblePadX are the room inside the person's message.
	bubblePadY = 8
	bubblePadX = 14
	// lineHeight is the line height of the conversation's text, as a
	// multiple of its size.
	lineHeight = 1.66
)

// stream builds the conversation from the top down, in the reading column,
// drawn only where it is in view: what the person said, the work, which folds
// to one line once it is over, and the final reply under it. Where it stands
// by itself is its standing's to say.
func (a *App) stream(cv *conversation) {
	cv.theme = a.markdownTheme()
	index := ui.NewMemoFunc(func() streamIndex {
		run := cv.state().Run()
		return indexRows(cv.withSettingsNote(streamRows(cv.shown().Items, run), run))
	}, nil)
	replies := replyIndex{}
	hits := ui.NewMemoFunc(func() []findHit {
		if !a.find.open.Get() {
			clear(replies)
			return nil
		}
		return replies.hits(index.Get().rows, findSpot{query: a.find.query.Get(), words: a.find.words.Get()})
	}, nil)
	mark := ui.NewMemo(func() string { return markedRow(index.Get(), hits.Get(), a.find.at.Get()) })
	cv.spot = ui.NewMemo(func() findSpot {
		spot := findSpotOf(hits.Get(), a.find.at.Get(), a.find.query.Get())
		spot.words = a.find.words.Get()
		return spot
	})
	left := ui.NewMemo(func() int {
		if at, ok := index.Get().at[a.back.Get().key]; ok {
			return at
		}
		return math.MaxInt
	})
	view := streamView{cv: cv, index: index, mark: mark, left: left}
	var height ui.Reader[ui.Size]
	cv.list = ui.List(func() []string { return index.Get().messages }, func(key string) string { return key }, func(key string, _ ui.ListRow) {
		a.exchange(view, key, func() float32 {
			if cv.stands.top.Get() != key {
				return 0
			}
			return height.Get().Height - 2*streamPad
		})
	}).FollowEnd().FollowAnimation(ui.Smooth)
	height = cv.list.Size()
	// [IMPORTANT] a row with no width is sized by its content: the list then shapes the text of a reply on one line and at its widest word, at each frame it streams.
	cv.list.RowStyle(s.Width(s.Fill))
	cv.list.Style(s.Grow(1), s.MinHeight(0), s.Padding(streamPad, 0),
		s.When(a.find.open.Get, s.Margin(findInset+findHeight, 0, 0, 0)))
	a.keepPlace(cv)
	a.stand(cv, index)
	fadeEdges(cv.list.Element)
	a.findFollow(cv, index, hits)
	a.pills(cv)
	a.outline(cv, index, height)
	a.findBar(hits)
}

// keepPlace starts the stream's list where the conversation was left, and
// keeps where it is scrolled to from then on. A conversation left at its end
// starts at its end, so that it shows what came while another was open.
func (a *App) keepPlace(cv *conversation) {
	if cv.atEnd {
		cv.place = ui.NewScrollState()
	} else {
		// [IMPORTANT] a list that follows its end shows its end in its first layout, over the place it is given, unless it is held.
		cv.list.HoldPlace()
	}
	cv.list.TrackScroll(cv.place)
	seen := false
	ui.Watch(cv.list.AtEnd, func(at, _ bool) {
		// [IMPORTANT] a list says it is not at its end before its first layout, which must not count as the place the person left.
		if at || seen {
			cv.atEnd = at
		}
		seen = seen || at
	})
}

// shownAsItComes shows a reply's text the moment it arrives, with no pace
// and no fade that would lag behind the stream.
var shownAsItComes = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

// edgeFade is how far, in points, the text fades as it scrolls under the
// header and behind the dock.
const edgeFade = 16

// fadeEdges fades a list's text out over edgeFade at its top and bottom
// edges, so that nothing is cut by a hard line, and fits the fade to the
// list's height as it changes.
func fadeEdges(list ui.Element) {
	size := list.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { maskEnds(list, h, edgeFade, 1, 1) })
}

// fadeMore fades a list out over reach toward an end with more past it. An
// end that is in view stays clear, and the fade comes as the list scrolls
// away from it.
func fadeMore(list ui.Element, place *ui.ScrollState, reach float32) {
	type ends struct{ height, over, under float32 }
	size := list.Size()
	ui.Watch(func() ends {
		return ends{size.Get().Height, min(place.Y()/reach, 1), min((place.MaxY()-place.Y())/reach, 1)}
	}, func(e, _ ends) { maskEnds(list, e.height, reach, e.over, e.under) })
}

// pagePane gives a pane that scrolls a page its place, the room its row or
// column has left, and the fade toward an end with more past it.
func pagePane(pane ui.Element, place *ui.ScrollState) ui.Element {
	pane.TrackScroll(place).Style(s.Grow(1), s.MinHeight(0))
	fadeMore(pane, place, edgeFade)
	return pane
}

// scrolling builds a view of what fn builds that scrolls once it is taller
// than most, and fades toward an end with more past it.
func scrolling(most float32, fn func()) ui.Element {
	place := ui.NewScrollState()
	view := ui.ScrollView().Style(s.MaxHeight(most)).Children(fn)
	view.TrackScroll(place)
	fadeMore(view, place, edgeFade)
	return view
}

// maskEnds fades a list of the given height over reach at both ends: at 1
// nothing is left at the very edge, and at 0 nothing fades.
func maskEnds(list ui.Element, height, reach, over, under float32) {
	if height <= 2*reach {
		list.Mask()
		return
	}
	solid := s.RGB(0, 0, 0)
	at := reach / height
	list.Mask(ui.Mask{Image: ui.LinearGradient{Angle: straightDown, Stops: []ui.GradientStop{
		{Color: solid.Alpha(1 - over)}, {Color: solid, At: at}, {Color: solid, At: 1 - at}, {Color: solid.Alpha(1 - under), At: 1},
	}}})
}

// straightDown is the angle of a gradient from top to bottom, in degrees.
const straightDown = 180

// pills builds what floats over the composer, side by side: the way back from
// another version, and the way to the end of the conversation.
func (a *App) pills(cv *conversation) {
	ui.Row().Key("pills").Style(s.NoShrink(true), s.Justify(s.Center), s.Gap(gapLoose), s.Height(0)).Children(func() {
		ui.Show(cv.elsewhere, func() {
			a.pill("current", "Back to current version", iconBack).OnClick(a.toCurrent)
		})
		// [IMPORTANT] a list not yet laid out is not at its end either; the
		// pill would flash as a conversation opens.
		ui.Show(func() bool {
			atEnd := cv.list.AtEnd()
			first, last := cv.list.Visible()
			// The bar under the last reply shows nothing until the pointer is there.
			return last >= first && !atEnd && cv.stands.below(cv.place) > barGap+barHeight && !cv.stands.on.Get()
		}, func() {
			a.pill("jump", "Jump to latest", iconDown).OnClick(cv.scrollToEnd)
		})
	})
}

// pill builds one of the pills.
func (a *App) pill(key, label string, svg *ui.SVG) ui.Element {
	pill := ui.ButtonBase().Key(key).Label(label).Style(s.Height(controlHeight), s.Padding(0, padControl+3, 0, padControl+3), s.Radius(controlHeight/2), s.Margin(-(controlHeight+gapLoose), 0, 0, 0), s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.Gap(gapTight), pillMotion)
	a.floating(pill, controlHeight/2)
	return pill.Children(func() {
		ui.Icon(svg).Style(s.Width(iconSize-3), s.Height(iconSize-3))
		ui.Text(label).Style(s.SingleLine(true))
	})
}

// pillMotion is how a pill comes and goes: it fades,
// rising a little as it comes.
var pillMotion = s.Of(
	s.Enter(s.Opacity(0), s.Y(pillRise)),
	s.Exit(s.Opacity(0), s.Y(pillRise)),
	ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Pose: true}),
)

// pillRise is how far the pill rises as it comes, in points.
const pillRise = 6

// item builds one item of the conversation by its kind.
func (a *App) item(cv *conversation, it *timeline.Item) {
	switch it.Kind {
	case timeline.ItemUser:
		a.userMessage(cv, it)
	case timeline.ItemThinking:
		a.thinking(cv, it, func(line func()) { line() })
	case timeline.ItemReply:
		a.replyMessage(cv, it)
	case timeline.ItemTool:
		a.toolLine(cv, it)
	case timeline.ItemNotice:
		a.notice(it)
	case timeline.ItemCompaction:
		a.compaction(cv, it)
	case timeline.ItemRunEnd:
		a.runEnd(it)
	}
}

// userBubble builds the person's message: its files, and its text under them,
// filled and no wider than bubbleWidth. A message that is files alone has no
// text to show, and its menu opens on the files.
func (a *App) userBubble(cv *conversation, it *timeline.Item) {
	files := handedOf(it)
	message := ui.Column().Style(s.Align(s.End), s.MinWidth(0), a.arrival(it.Text, files))
	message.Children(func() {
		a.sentFiles(files)
		if len(files) > 0 && onlyMarks(it.Text) {
			a.userMenu(message, cv, it)
			return
		}
		bubble := a.bubbleText(cv, it, files).Style(s.FontSize(a.bodySize), s.LineHeight(lineHeight), s.Padding(bubblePadY, bubblePadX), s.Radius(radiusBubble), s.Background(a.look.fill2), s.MaxWidth(bubbleWidth))
		a.userMenu(bubble, cv, it)
	})
}

// thinking builds the model's reasoning as one line that unfolds:
// "Thinking" while it arrives, and how long it took once the reply follows.
// place builds the line it is given where the line stands.
func (a *App) thinking(cv *conversation, it *timeline.Item, place func(line func())) {
	open := func() bool { return cv.open.Has(it.ID) }
	a.fold(folding{key: it.ID, open: open, cv: cv}, func(*ui.Animated) {
		place(func() {
			line := ui.ButtonBase().Key("fold-"+it.ID).Style(s.AlignSelf(s.Start), s.Height(toolRow), s.FontSize(sizeUI), s.TextColor(a.look.text2), s.When(open, s.TextColor(a.look.text)), s.Hover(s.TextColor(a.look.text)))
			line.Children(func() {
				ui.Text(func() string {
					cv.state()
					return thoughtLabel(it)
				}).Style(s.SingleLine(true))
			})
			line.OnClick(func() {
				cv.toggle(it.ID)
			})
		})
	}, func() {
		ui.Text(func() string {
			cv.state()
			return it.Text
		}).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.TextColor(a.look.text2), s.Padding(gapLoose, toolPad), s.Radius(radiusBlock), s.Background(a.look.fill))
	})
}

// thoughtLabel is the line of the model's reasoning.
func thoughtLabel(it *timeline.Item) string {
	if it.Streaming {
		return "Thinking"
	}
	if took := seconds(it.Elapsed); took != "" {
		return "Thought for " + took
	}
	return "Thought"
}

// replyLook is what a reply's Markdown is made with that changes while it
// shows: the size of its text, whether its code wraps, and the widest a
// column of its tables grows, in ems.
type replyLook struct {
	size   float32
	wrap   bool
	widest float32
}

// reply builds the model's reply as Markdown, which streams while the reply
// arrives. A reply cut off by an Interrupt is muted and says so. Its text
// is selected as one, and its menu copies and quotes it. Its tables fit the
// column, their cells wrapped. The Markdown reads its options as each block
// shows, so it is made anew when its look changes: the text size or the
// wrapping of code the person chose, or the widest its tables' columns may
// grow, as the toolkit lays a table out again only as a new view.
func (a *App) reply(cv *conversation, it *timeline.Item) {
	col := ui.Column().Style(s.Gap(gapLoose)).Selectable()
	a.replyMenu(col, cv, it)
	cutOff := func() bool {
		cv.state()
		return it.CutOff
	}
	fitted := *cv.theme
	fitted.FontSize = ui.Untrack(a.bodySize)
	widest := a.fitTables(col, it.Text, &fitted)
	col.Children(func() {
		ui.DynamicOn(func() replyLook {
			return replyLook{size: a.bodySize(), wrap: a.prefs.Get().WrapCode, widest: widest()}
		}, func(look replyLook) {
			theme := *cv.theme
			theme.FontSize, theme.TableMaxColumn = look.size, look.widest
			opts := markdown.Options{Theme: &theme, Reveal: &shownAsItComes, ShareSelection: true, WrapCode: look.wrap}
			md := markdown.Stream(func() string {
				cv.state()
				return it.Text
			}, func() bool {
				cv.state()
				return !it.Streaming
			}, &opts)
			md.HighlightText(&ui.TextHighlight{
				Terms: func() []string { return cv.spot.Get().needles() },
				Current: func() int {
					if spot := cv.spot.Get(); spot.item == it.ID && cv.found.Get().move == a.find.moves.Get() {
						return spot.nth
					}
					return -1
				},
				Color: a.look.found, CurrentColor: a.look.foundNow,
			})
			md.Style(ui.LiveOpacity(func() float32 {
				if cutOff() {
					return alphaMuted
				}
				return 1
			}))
		})
		ui.Show(cutOff, func() { a.rule("Interrupted") })
	})
}

// noticeIcon returns the quiet icon for a centered notice pill.
func noticeIcon(kind string) *ui.SVG {
	if kind == core.NoticeTimeAway {
		return clockIcon
	}
	return iconAbout
}

// notice builds a centered pill: something the conversation was told that
// nobody typed, with a quiet icon saying whether time passed or another notice
// arrived.
func (a *App) notice(it *timeline.Item) {
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.Padding(gapTight-2, bubblePadX), s.Radius(radiusBlock), s.Background(a.look.fill), s.TextColor(a.look.text2)).Children(func() {
			a.mark(noticeIcon(it.NoticeKind), a.look.muted, noticePillIcon)
			ui.Text(it.Text).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
	})
}

// rule builds a line across the column with a caption in its middle, which
// it returns.
func (a *App) rule(text string) ui.Element {
	return a.ruleWith(nil, text)
}

// ruleWith builds a line across the column with an optional icon before its
// caption, returning the caption element so callers can restyle it.
func (a *App) ruleWith(glyph *ui.SVG, text string) (caption ui.Element) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose+gapTight)).Children(func() {
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(a.look.line))
		if glyph == nil {
			caption = a.label(text)
		} else {
			caption = ui.Row().Style(s.Gap(gapTight-1), s.TextColor(a.look.muted), s.NoShrink(true)).Children(func() {
				ui.Icon(glyph).Style(s.Width(noticePillIcon), s.Height(noticePillIcon), s.NoShrink(true))
				ui.Text(text).Style(s.FontSize(sizeCaption), s.SingleLine(true))
			})
		}
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(a.look.line))
	})
	return caption
}

// runEnd builds what is said when a Run did not complete: a quiet line for
// a Run the person stopped, and a red block that says why one failed, with
// what the provider answered.
func (a *App) runEnd(it *timeline.Item) {
	if it.Status == core.RunStatusCanceled {
		a.rule("Stopped")
		return
	}
	text := failureText(contract.LastRun{Status: string(it.Status), Error: string(it.Cause)})
	if it.Error != "" {
		text += "\n" + it.Error
	}
	ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start), s.Padding(gapLoose, bubblePadX), s.Radius(radiusBlock), s.TextColor(a.look.bad), s.Background(a.look.badSoft)).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
		ui.Text(text).Selectable().Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(0))
	})
}

// noBorder is a border that draws nothing. It is not the zero color, which
// the Markdown theme reads as "use the default border".
var noBorder = s.RGBA(1, 1, 1, 0)

// markdownTheme is the look of a reply's Markdown. Its colors are pairs,
// which follow the window's appearance as they paint; the size of its text
// is set by each reply, as the person chose it.
func (a *App) markdownTheme() *markdown.Theme {
	t := markdown.DefaultTheme(lightTheme)
	t.LineHeight = lineHeight
	t.Text, t.Muted, t.Link, t.Strong = a.look.text, a.look.muted, a.look.text, a.look.text
	t.CodeFont, t.Code, t.CodeBackground = "monospace", a.look.text, a.look.fill
	t.CodeBlockBackground, t.CodeBlockBorder, t.CodeBlockRadius = a.look.fill, noBorder, radiusBlock
	t.Rule, t.QuoteBar, t.QuoteText = a.look.line, a.look.line2, a.look.text2
	t.TableBorder, t.TableHeader = a.look.line, a.look.fill
	t.CodeColors = a.codeColors()
	return t
}

// codeColors colors code in one ink: a keyword is heavier, a string and a
// number lighter, a comment lightest. No hue tells one kind from another.
func (a *App) codeColors() *markdown.CodeColors {
	t := &markdown.CodeColors{Text: a.look.text}
	for kind := range t.Tokens {
		t.Tokens[kind] = markdown.TokenStyle{Color: a.look.text}
	}
	t.Tokens[syntax.TokenKeyword] = markdown.TokenStyle{Color: a.look.text, Bold: true}
	for _, kind := range []syntax.TokenKind{syntax.TokenString, syntax.TokenNumber, syntax.TokenConstant, syntax.TokenEscape, syntax.TokenRegexp} {
		t.Tokens[kind] = markdown.TokenStyle{Color: a.look.text2}
	}
	for _, kind := range []syntax.TokenKind{syntax.TokenComment, syntax.TokenPunctuation, syntax.TokenMeta} {
		t.Tokens[kind] = markdown.TokenStyle{Color: a.look.muted}
	}
	t.Tokens[syntax.TokenInserted] = markdown.TokenStyle{Color: a.look.ok}
	t.Tokens[syntax.TokenDeleted] = markdown.TokenStyle{Color: a.look.bad}
	return t
}
