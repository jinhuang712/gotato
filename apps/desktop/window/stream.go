package window

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/apps/desktop/timeline"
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
// drawn only where it is in view: what the person and the model said, and
// between them the work, which folds to one line once it is over. It follows
// its end while a reply streams, until the person scrolls up.
func (a *App) stream(cv *conversation) {
	cv.theme = a.markdownTheme()
	index := ui.NewMemoFunc(func() streamIndex {
		st := cv.state()
		return indexRows(streamRows(st.Items(), st.Run()))
	}, nil)
	hits := ui.NewMemoFunc(func() []findHit {
		if !a.find.open.Get() {
			return nil
		}
		return findHits(index.Get().rows, a.find.query.Get())
	}, nil)
	mark := ui.NewMemo(func() string { return markedRow(index.Get(), hits.Get(), a.find.at.Get()) })
	left := ui.NewMemo(func() int {
		if at, ok := index.Get().at[a.back.Get().key]; ok {
			return at
		}
		return math.MaxInt
	})
	view := streamView{cv: cv, index: index, mark: mark, left: left}
	cv.list = ui.List(func() []streamRow { return index.Get().stable }, streamRow.key, func(r streamRow, row ui.ListRow) {
		a.streamRow(view, r, row)
	}).FollowEnd().FollowAnimation(ui.Smooth)
	// [IMPORTANT] a row with no width is sized by its content: the list then shapes the text of a reply on one line and at its widest word, at each frame it streams.
	cv.list.RowStyle(s.Width(s.Fill))
	cv.list.Style(s.Grow(1), s.MinHeight(0), s.Padding(streamPad, 0))
	a.keepPlace(cv)
	fadeEdges(cv.list.Element)
	a.findFollow(cv, hits)
	a.jumpToEnd(cv)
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

// streamView is what the rows of one conversation's stream share: where each
// row is, the row the find field marks, and the first row the next message
// leaves behind.
type streamView struct {
	cv    *conversation
	index *ui.Memo[streamIndex]
	mark  *ui.Memo[string]
	left  *ui.Memo[int]
}

// over is the room over the row at: none over the first, and none under a
// row whose bar parts the two.
func (v streamView) over(at int) float32 {
	rows := v.index.Get().rows
	if at <= 0 || (at <= len(rows) && rows[at-1].hasBar()) {
		return 0
	}
	return streamGap
}

// streamRow builds one row of the stream in the reading column: an item, or
// a run of work, under the room that parts it from the row over it. The
// row of the current match of the find field is marked, and the rows the
// next message leaves behind are faint.
func (a *App) streamRow(v streamView, r streamRow, row ui.ListRow) {
	key := r.key()
	over := ui.NewMemo(func() float32 { return v.over(row.Index()) })
	ui.Row().Style(s.Justify(s.Center), s.Dynamic(func() s.Attr { return s.Padding(over.Get(), dockPad, 0, dockPad) })).Children(func() {
		col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(columnWidth),
			s.When(func() bool { return v.mark.Get() == key }, findMarkStyle),
			s.When(func() bool { return row.Index() >= v.left.Get() }, s.Opacity(alphaLeft)))
		col.Children(func() {
			if r.item != nil {
				a.item(v.cv, r.item)
				return
			}
			a.work(v.cv, key, func() streamRow { return v.index.Get().row(key) })
		})
	})
}

// streamIndex is the rows of the stream, the same rows as the list keeps
// them, and where each key is among them.
type streamIndex struct {
	rows   []streamRow
	stable []streamRow
	at     map[string]int
}

// indexRows indexes rows. A row the list keeps holds only what names it: an
// item, which changes in place, or the first line of a run of work, so that
// a row stays made while what it shows changes, and reads the rest in its
// bindings.
func indexRows(rows []streamRow) streamIndex {
	ix := streamIndex{rows: rows, stable: make([]streamRow, len(rows)), at: make(map[string]int, len(rows))}
	for i, r := range rows {
		switch {
		case r.item != nil:
			ix.stable[i] = streamRow{item: r.item}
		case len(r.work) > 0:
			ix.stable[i] = streamRow{work: r.work[:1]}
		default:
			ix.stable[i] = streamRow{live: true}
		}
		ix.at[r.key()] = i
	}
	return ix
}

// row is the row of a key, or no row once it went.
func (ix streamIndex) row(key string) streamRow {
	if i, ok := ix.at[key]; ok {
		return ix.rows[i]
	}
	return streamRow{}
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
	ui.Watch(func() float32 { return list.Size().Get().Height }, func(h, _ float32) {
		if h <= 2*edgeFade {
			list.Mask()
			return
		}
		solid := s.RGB(0, 0, 0)
		at := float32(edgeFade) / h
		list.Mask(ui.Mask{Image: ui.LinearGradient{Angle: straightDown, Stops: []ui.GradientStop{
			{Color: s.Transparent}, {Color: solid, At: at}, {Color: solid, At: 1 - at}, {Color: s.Transparent, At: 1},
		}}})
	})
}

// straightDown is the angle of a gradient from top to bottom, in degrees.
const straightDown = 180

// jumpToEnd builds the pill that shows once the person scrolled up: the
// view stopped following the reply, and one click goes back to its end.
func (a *App) jumpToEnd(cv *conversation) {
	ui.Row().Key("jump-row").Style(s.NoShrink(true), s.Justify(s.Center), s.Height(0)).Children(func() {
		// [IMPORTANT] a list not yet laid out is not at its end either; the
		// pill would flash as a conversation opens.
		ui.Show(func() bool {
			atEnd := cv.list.AtEnd()
			first, last := cv.list.Visible()
			return last >= first && !atEnd
		}, func() {
			pill := ui.ButtonBase().Key("jump").Label("Jump to latest").Style(s.Height(controlHeight), s.Padding(0, padControl+3, 0, padControl+3), s.Radius(controlHeight/2), s.Margin(-(controlHeight+gapLoose), 0, 0, 0), s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.Gap(gapTight), pillMotion)
			a.floating(pill, controlHeight/2)
			pill.Children(func() {
				ui.Icon(iconDown).Style(s.Width(iconSize-3), s.Height(iconSize-3))
				ui.Text("Jump to latest").Style(s.SingleLine(true))
			})
			pill.OnClick(cv.scrollToEnd)
		})
	})
}

// pillMotion is how the "Jump to latest" pill comes and goes: it fades,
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
		a.thinking(cv, it)
	case timeline.ItemReply:
		a.replyMessage(cv, it)
	case timeline.ItemTool:
		a.toolLine(cv, it)
	case timeline.ItemNotice:
		a.notice(it.Text)
	case timeline.ItemCompaction:
		a.compaction(cv, it)
	case timeline.ItemRunEnd:
		a.runEnd(it)
	}
}

// userBubble builds the person's message: its files, and its text under them,
// filled and no wider than bubbleWidth. A message that is files alone has no
// text to show.
func (a *App) userBubble(it *timeline.Item) {
	files := handedOf(it)
	ui.Column().Style(s.Align(s.End), s.MinWidth(0), a.arrival(it.Text, files)).Children(func() {
		a.sentFiles(files)
		if len(files) > 0 && onlyMarks(it.Text) {
			return
		}
		bubble := a.bubbleText(it.Text, files).Style(s.FontSize(a.bodySize), s.LineHeight(lineHeight), s.Padding(bubblePadY, bubblePadX), s.Radius(radiusBubble), s.Background(a.look.fill2), s.MaxWidth(bubbleWidth))
		a.userMenu(bubble, it)
	})
}

// thinking builds the model's reasoning as one line that unfolds:
// "Thinking" while it arrives, and how long it took once the reply follows.
func (a *App) thinking(cv *conversation, it *timeline.Item) {
	open := func() bool { return cv.open.Has(it.ID) }
	a.fold(folding{key: it.ID, open: open, cv: cv}, func(*ui.Animated) {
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
	}, func() {
		ui.Text(func() string {
			cv.state()
			return it.Text
		}).Selectable().Style(s.FontSize(sizeUI), s.LineHeight(lineHeight), s.TextColor(a.look.text2), s.Padding(gapLoose, toolPad), s.Radius(radiusControl), s.Background(a.look.fill))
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
	a.replyMenu(col, it)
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

// notice builds a centered pill: something the conversation was told that
// nobody typed.
func (a *App) notice(text string) {
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Padding(gapTight-2, bubblePadX), s.Radius(radiusBlock), s.Background(a.look.fill))
	})
}

// rule builds a line across the column with a caption in its middle, which
// it returns.
func (a *App) rule(text string) (caption ui.Element) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose+gapTight)).Children(func() {
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(a.look.line))
		caption = a.label(text)
		ui.Box().Style(s.Height(1), s.Grow(1), s.Background(a.look.line))
	})
	return caption
}

// runEnd builds what is said when a Run did not complete: a quiet line for
// a Run the person stopped, and a red block for one that failed.
func (a *App) runEnd(it *timeline.Item) {
	if it.Status == core.RunStatusCanceled {
		a.rule("Stopped")
		return
	}
	text := "Failed"
	if it.Status == core.RunStatusDeadlineExceeded {
		text = "Ran out of time"
	}
	if it.Cause != "" {
		text += ": " + string(it.Cause)
	}
	if it.Error != "" {
		text += "\n" + it.Error
	}
	ui.Text(text).Selectable().Style(s.FontSize(sizeUI), s.TextColor(a.look.bad), s.Padding(gapLoose, bubblePadX), s.Radius(radiusControl), s.Background(a.look.badSoft))
}

// compaction builds the rule of a compaction. A click unfolds what the model
// is sent in place of what was closed, when the Segment says it.
func (a *App) compaction(cv *conversation, it *timeline.Item) {
	text := compactionText(it.Compaction)
	if it.Text == "" {
		a.rule(text)
		return
	}
	open := func() bool { return cv.open.Has(it.ID) }
	a.fold(folding{key: it.ID, open: open, cv: cv}, func(*ui.Animated) {
		ui.ButtonBase().Key("fold-" + it.ID).Label(text).Group().Children(func() {
			a.rule(text).Style(s.When(open, s.TextColor(a.look.text2)), s.GroupHover(s.TextColor(a.look.text2)))
		}).OnClick(func() { cv.toggle(it.ID) })
	}, func() { a.outputBlock(func() string { return it.Text }) })
}

// compactionText says what a compaction did to the Context.
func compactionText(k *core.Compaction) string {
	if k == nil {
		return "Context compacted"
	}
	return fmt.Sprintf("Context compacted, %s to %s tokens", thousands(k.TokensBefore), thousands(k.TokensAfter))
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
	t.CodeBlockBackground, t.CodeBlockBorder, t.CodeBlockRadius = a.look.fill, noBorder, radiusControl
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
