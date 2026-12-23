package window

import "github.com/egoist/mygo/ui"

const usageTarget = "usage"

type inspectionTarget struct {
	card string
	item string
}

// ToggleContext opens Context from the conversation or another card.
// Invoking it again returns to the conversation.
func (a *App) ToggleContext() {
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

func (r *inspectionRows) row(key string) *ui.Signal[bool] {
	if r.open[key] == nil {
		r.open[key] = ui.NewSignal(false)
	}
	return r.open[key]
}
