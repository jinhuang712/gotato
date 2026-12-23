package window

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

// dockBlocks builds what sits over the composer: a banner when something is
// wrong, the way to connect a model while none is, the messages that were
// dropped or refused, a suggested size, the rules the Agent suggests, the cards
// that stand there, and the messages that wait. Each shows while it has
// something to show, in the open conversation.
func (a *App) dockBlocks() {
	a.banner()
	a.models.connectLine()
	a.droppedLine()
	a.givenBack()
	a.sizeHint()
	a.suggested.ruleCard()
	a.cards.cardsIn(placeComposer)
	a.queueBlock()
}
