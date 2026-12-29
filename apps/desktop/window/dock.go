package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the blocks over the composer, in points.
const (
	// blockHead is the height of a block's first line, blockPad the room
	// left and right inside it, and blockFoot the room under its last line.
	blockHead = 34
	blockPad  = 12
	blockFoot = 10
	// queueRow is the height of one queued message.
	queueRow = 26
	// noticePadY is the room over and under a line of text over the composer,
	// which makes it as high as one with a button.
	noticePadY = 13
)

// hasDockNotices reports whether any non-card notice or queue block over the
// composer currently has content to show.
func (a *App) hasDockNotices() bool {
	if a.bannerText(a.convs.current()).text != "" {
		return true
	}
	if a.models.unconnected() && a.link.Get() == linkUp {
		return true
	}
	if len(a.convs.dropped()) > 0 || len(a.unsentHere()) > 0 || len(a.convs.queued()) > 0 {
		return true
	}
	if _, ok := a.sizes.hinted(); ok {
		return true
	}
	return a.suggested.suggestionNow().ID != ""
}

// dockNoticesCap returns the max height of the combined notice and queue scroll
// area over the composer so stacked blocks never push Stop off-screen.
func (a *App) dockNoticesCap() float32 {
	folderH := float32(dockMore)
	if a.convs.current() == nil {
		folderH = controlHeight
	}
	return a.room.dockNoticesCap(a.compose.cardChrome.Get(), a.cards.composerHeight.Get(), folderH)
}

// dockBlocks builds what sits over the composer: a banner when something is
// wrong, the way to connect a model while none is, the messages that were
// dropped or refused, a suggested size, the rules the Agent suggests, the cards
// that stand there, and the messages that wait. Each shows while it has
// something to show, in the open conversation.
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
				a.queueBlock()
			})
		})
	})
	a.cards.cardsIn(placeComposer)
}
