package window

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
		if at, ok := index.Get().at[a.draft.back.Get().key]; ok {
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
	a.find.follow(cv, index, hits)
	a.pills(cv)
	a.outline(cv, index, height)
	a.find.bar(hits)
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
	message := ui.Column().Style(s.Align(s.End), s.MinWidth(0), a.handing.arrival(it.Text, files))
	message.Children(func() {
		a.handing.sentFiles(files)
		if len(files) > 0 && onlyMarks(it.Text) {
			a.userMenu(message, cv, it)
			return
		}
		bubble := a.handing.bubbleText(cv, it, files).Style(s.FontSize(a.prefs.bodySize), s.LineHeight(lineHeight), s.Padding(bubblePadY, bubblePadX), s.Radius(radiusBubble), s.Background(a.look.fill2), s.MaxWidth(bubbleWidth))
		a.userMenu(bubble, cv, it)
	})
}
