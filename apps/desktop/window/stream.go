package window

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the conversation's stream, in points.
const (
	// streamPad is the room over the first row and under the last, and
	// streamGap the room between two rows.
	streamPad = 20
	streamGap = 18
	// exchangeGap is the extra space before the next question.
	exchangeGap = 32
	// bubblePadY and bubblePadX are the room inside the person's message.
	bubblePadY = 8
	bubblePadX = 14
	// lineHeight is the line height of the conversation's text, as a
	// multiple of its size.
	lineHeight = 1.66
)

// streamView is one showing of a conversation's stream: all that is made with
// it, and goes with it. What the window remembers of the conversation until the
// next showing is the conversation's place.
type streamView struct {
	glide

	cv *conversation
	// index is where each row is, and list the exchanges, which are drawn only
	// where they are in view.
	index *ui.Memo[streamIndex]
	list  *ui.ListElement[string, string]
	// theme is the look of the replies' Markdown.
	theme *markdown.Theme

	// spot is what the find field looks for and its current match, mark the row
	// it marks whole, and found the row it went to last.
	spot  *ui.Memo[findSpot]
	mark  *ui.Memo[string]
	found *ui.Signal[foundRow]
	// left is the first row that the next message leaves behind.
	left *ui.Memo[int]
	// moving is where the one moving mark is, and fading the one that goes out.
	moving *ui.Memo[markAt]
	markIn time.Time // when the next mark can begin to fade in
	fading *ui.Signal[fadingMark]
	// compactingFrom is when the compaction in flight began, and zero for one
	// that began before this showing.
	compactingFrom time.Time

	// made is each exchange that is drawn, by its key.
	made map[string]madeExchange
	// text is the text the model writes or wrote last, when it does not work on
	// under it.
	text string
	// stay is where the rows that come put a message.
	stay spot
	// onceFolded runs fn once work that starts to fold is folded.
	onceFolded func(fn func())
}

// stream builds the conversation from the top down, in the reading column: what
// the person said, the work, which folds to one line once it is over, and the
// final reply under it.
func (a *App) stream(cv *conversation) {
	v := &streamView{
		cv: cv, theme: markdownTheme(), found: ui.NewSignal(foundRow{}), fading: ui.NewSignal(fadingMark{}), made: map[string]madeExchange{},
		index: ui.NewMemoFunc(func() streamIndex { return indexRows(cv.rows()) }, nil),
		glide: newGlide(),
	}
	v.left = ui.NewMemo(func() int {
		if at, ok := v.index.Get().at[a.draft.back.Get().key]; ok {
			return at
		}
		return math.MaxInt
	})
	prefs := ui.Current().Preferences
	v.moving = ui.NewMemo(func() markAt {
		if prefs().ReduceMotion {
			return markAt{}
		}
		return a.movingMark(v)
	})
	v.fadeMarks()
	v.timeCompacting()
	hits := a.find.look(v)
	a.streamList(v)
	cv.view = v
	ui.OnCleanup(func() {
		// Another showing may be made before this one goes.
		if cv.view == v {
			cv.view = nil
		}
	})
	ui.Watch(v.way.Get, func(left, _ float32) { v.moveOn(left) })
	v.followRows()
	a.find.follow(v, hits)
	a.pills(v)
	a.outline(v)
	a.find.bar("Find in the conversation", func() int { return len(hits.Get()) })
}

// streamList builds the list of the exchanges, and starts it where the
// conversation was left.
func (a *App) streamList(v *streamView) {
	v.list = ui.List(func() []string { return v.index.Get().messages }, func(key string) string { return key }, func(key string, _ ui.ListRow) {
		a.exchange(v, key)
	}).FollowEnd().FollowAnimation(ui.Smooth)
	// [IMPORTANT] a row with no width is sized by its content: the list then shapes the text of a reply on one line and at its widest word, at each frame it streams.
	v.list.RowStyle(s.Width(s.Fill))
	v.list.Style(s.Grow(1), s.MinHeight(0), s.Padding(streamPad, 0),
		s.When(a.find.open.Get, s.Margin(findInset+findHeight, 0, 0, 0)))
	place := v.cv.place
	if place.atEnd {
		// What came while another conversation was open shows.
		place.scroll = ui.NewScrollState()
	}
	keepPlace(v.list, place.scroll, &place.atEnd)
	fadeEdges(v.list.Element)
}

// room is the least height of the exchange of a key: that of the view for the
// one that has the room.
func (v *streamView) room(key string) float32 {
	if v.cv.place.top.Get() != key {
		return 0
	}
	return v.list.Size().Get().Height - 2*streamPad
}

// keepPlace starts a list that follows its end where the person left it, and
// keeps in atEnd whether it shows its end from then on. scroll is where it is
// scrolled to.
func keepPlace[T any, K comparable](list *ui.ListElement[T, K], scroll *ui.ScrollState, atEnd *bool) {
	if !*atEnd {
		// [IMPORTANT] a list that follows its end shows its end in its first layout, over the place it is given, unless it is held.
		list.HoldPlace()
	}
	list.TrackScroll(scroll)
	seen := false
	ui.Watch(list.AtEnd, func(at, _ bool) {
		// [IMPORTANT] a list says it is not at its end before its first layout, which must not count as the place the person left.
		if at || seen {
			*atEnd = at
		}
		seen = seen || at
	})
}

// pills builds what floats over the composer, side by side: the way back from
// another version, and the way to the end of the conversation.
func (a *App) pills(v *streamView) {
	ui.Row().Key("pills").Style(s.NoShrink(true), s.Justify(s.Center), s.Gap(gapLoose), s.Height(0)).Children(func() {
		ui.Show(v.cv.elsewhere, func() {
			pill("current", "Back to current version", iconBack).OnClick(func() { a.toCurrent(v) })
		})
		// [IMPORTANT] a list not yet laid out is not at its end either; the pill would flash as a conversation opens.
		ui.Show(func() bool {
			atEnd := v.list.AtEnd()
			first, last := v.list.Visible()
			// The bar under the last reply shows nothing until the pointer is there.
			return last >= first && !atEnd && v.below() > barGap+barHeight && !v.on.Get()
		}, func() {
			pill("jump", "Jump to latest", iconChevronDown).OnClick(v.followEnd)
		})
	})
}

// item builds one item of the conversation by its kind. at is the place of its
// mark, or nowhere for an item outside live work.
func (a *App) item(v *streamView, it *timeline.Item, at markAt) {
	switch it.Kind {
	case timeline.ItemUser:
		if reports(it) {
			a.report(v, it)
			return
		}
		a.userMessage(v, it)
	case timeline.ItemThinking:
		thinkingLine(v, it, at, func(line func()) { line() })
	case timeline.ItemReply:
		a.replyMessage(v, it)
	case timeline.ItemTool:
		if delegates(it) {
			a.spawnLine(v, it, at)
			return
		}
		a.toolLine(v, it, at)
	case timeline.ItemNotice:
		noticeLine(it)
	case timeline.ItemCompaction:
		if it.ID == compactingID {
			v.compactingLine()
			return
		}
		a.compaction(v, it)
	case timeline.ItemRunEnd:
		runEndLine(it)
	}
}

// userBubble builds the person's message: its files, and its text under them,
// filled and no wider than bubbleWidth. A message that is files alone has no
// text to show, and its menu opens on the files.
func (a *App) userBubble(v *streamView, it *timeline.Item) {
	files := handedOf(it)
	message := ui.Column().Style(s.Align(s.End), s.MinWidth(0), a.handing.arrival(v.cv.id, it.Message, it.Text, files))
	message.Children(func() {
		body, shown := sentContents(it, files)
		a.handing.sentFiles(shown, v.list.Size())
		if len(files) > 0 && body.Text == "" {
			a.userMenu(message, v.cv, it)
			return
		}
		bubble := a.handing.bubbleText(v, body, files).Style(s.FontSize(a.prefs.bodySize), s.LineHeight(lineHeight),
			s.Padding(bubblePadY, bubblePadX), s.Radius(radiusBubble), s.Background(colors.fill2), s.MaxWidth(bubbleWidth))
		a.userMenu(bubble, v.cv, it)
	})
}
