package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the blocks over the composer, in points.
const (
	// blockHead is the height of a block's first line, blockPad the room
	// left and right inside it, and blockFoot the room under its last line.
	blockHead = 34
	blockPad  = 12
	blockFoot = 10
	// queueRow is the height of one queued message, and queuePictureRow that of
	// one with pictures.
	queueRow        = 26
	queuePictureRow = 49
	// noticePadY is the room over and under a line of text over the composer,
	// which makes it as high as one with a button.
	noticePadY = 13
	// queueChrome is the non-row vertical height of the queue block.
	queueChrome = (blockHead - queueTrim) + (blockFoot - queueTrim)
	// minNoticeBand keeps a one-line dismissible banner reachable when both
	// notices and queued messages share a short window.
	minNoticeBand = 44
)

// hasDockNotices reports whether any notice block above the composer cards
// currently has content to show.
func (a *App) hasDockNotices() bool {
	if a.bannerText(a.convs.current()).text != "" {
		return true
	}
	if a.models.unconnected() && a.link.Get() == linkUp {
		return true
	}
	if len(a.convs.dropped()) > 0 || len(a.unsentHere()) > 0 {
		return true
	}
	if _, ok := a.sizes.hinted(); ok {
		return true
	}
	return a.suggested.suggestionNow().ID != ""
}

// queueHeight is the height of a queued message.
func queueHeight(m timeline.Queued) float32 {
	if withPictures(m) {
		return queuePictureRow
	}
	return queueRow
}

// dockBudget splits the vertical room above the composer between notices
// (above composer cards) and the queue block (directly above the composer).
func (a *App) dockBudget() (noticesCap, queueCap float32) {
	folderH := float32(dockMore)
	if a.convs.current() == nil {
		folderH = controlHeight
	}
	avail := a.room.dockNoticesCap(a.compose.cardChrome.Get(), a.cards.composerHeight.Get(), folderH)
	hasNotices := a.hasDockNotices()
	queue := a.convs.queued()
	if len(queue) == 0 {
		return avail, 0
	}
	queueWant := float32(queueChrome)
	for _, m := range queue[:min(len(queue), queueMaxRows)] {
		queueWant += queueHeight(m)
	}
	if !hasNotices {
		return 0, min(queueWant, avail)
	}
	budget := max(0, avail-gapLoose)
	if budget >= queueWant+minNoticeBand {
		return budget - queueWant, queueWant
	}
	noticesCap = min(budget, max(minNoticeBand, budget/2))
	return noticesCap, max(0, budget-noticesCap)
}

func (a *App) dockNoticesCap() float32 {
	notices, _ := a.dockBudget()
	return notices
}

func (a *App) dockQueueCap() float32 {
	_, queue := a.dockBudget()
	return queue
}

func (a *App) dockQueueListCap() float32 {
	return max(0, a.dockQueueCap()-queueChrome)
}

// dockBlocks builds what sits over the composer in spec order: bounded notices
// (banner, connect, dropped, unsent, size hint, rule suggestions), the cards
// over the composer, and the bounded queue directly over the composer.
func (a *App) dockBlocks() {
	a.suggested.followSuggestion()
	ui.Show(a.hasDockNotices, func() {
		ui.ScrollView().Style(s.Dynamic(func() s.Attr { return s.MaxHeight(a.dockNoticesCap()) })).Children(func() {
			ui.Column().Style(s.Gap(gapLoose)).Children(func() {
				a.banner()
				a.models.connectLine()
				a.droppedLine()
				a.givenBack()
				a.sizeHint()
				a.suggested.ruleCard()
			})
		})
	})
	a.cards.cardsIn(placeComposer)
	a.queueBlock()
}
