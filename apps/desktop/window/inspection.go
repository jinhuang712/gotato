package window

import "github.com/egoist/mygo/ui"

// usageTarget names the page of what the requests used, which has no card.
const usageTarget = "usage"

// inspectionTarget is the page of a card, by the card's name, and the item it
// opens at, or a file that shows in its place.
type inspectionTarget struct {
	card string
	item string
	// spot is the line of the changes of the file item that the page of the files opens
	// at, or none. code says that it shows the code instead, at lines unless there are none.
	spot  lineSpot
	code  bool
	lines lineRange
	file  *fileTarget
}

// ToggleContext opens Context from the conversation or another card.
// Invoking it again returns to the conversation.
func (a *App) ToggleContext() {
	a.showWindow()
	if a.panes.now.Peek().target.card == cardContext {
		a.panes.close()
		return
	}
	a.panes.showContext("")
}

// inspectionRows keeps disclosures while the two columns reflow or a
// request arrives. The initial jump from the conversation is consumed once.
type inspectionRows struct {
	open   map[string]*ui.Signal[bool]
	target string
}

// row is whether the row of a key is open.
func (r *inspectionRows) row(key string) *ui.Signal[bool] {
	if r.open[key] == nil {
		r.open[key] = ui.NewSignal(false)
	}
	return r.open[key]
}
