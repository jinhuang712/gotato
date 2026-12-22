package window

import "github.com/egoist/mygo/ui"

// showsContext reports whether an inspection is open over the conversation.
func (a *App) showsContext() bool {
	return a.inspection.Get().card != "" && !a.settingsShown.Get() && a.conv() != nil
}

const usageTarget = "usage"

type inspectionTarget struct {
	card string
	item string
}

func (a *App) openContextAt(item string) {
	a.openInspection(inspectionTarget{card: cardContext, item: item})
}

func (a *App) openInspection(target inspectionTarget) {
	if a.convs[a.selected.Peek()] == nil {
		return
	}
	a.inspection.Set(target)
	a.showOnly(paneContext)
}

func (a *App) collapseInspection() {
	a.inspection.Set(inspectionTarget{})
}

// ToggleContext opens Context from the conversation or another card.
// Invoking it again returns to the conversation.
func (a *App) ToggleContext() {
	if a.inspection.Peek().card == cardContext {
		a.collapseInspection()
		return
	}
	a.openContextAt("")
}

func (a *App) inspectionBusy(cv *conversation) bool {
	return a.sessionRunning(cv.id) || cv.history.compacting
}

func (a *App) contextKeys() {
	a.keys["context"].bind(a.ToggleContext)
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
