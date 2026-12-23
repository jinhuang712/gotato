package window

import "github.com/egoist/mygo/ui"

// showsInspection reports whether an inspection is open over the conversation.
func (p *panes) showsInspection() bool {
	return p.inspection.Get().card != "" && !p.settingsShown.Get() && p.convs.current() != nil
}

const usageTarget = "usage"

type inspectionTarget struct {
	card string
	item string
}

func (p *panes) openContextAt(item string) {
	p.openInspection(inspectionTarget{card: cardContext, item: item})
}

func (p *panes) openInspection(target inspectionTarget) {
	// [CONTRACT] an expanded view is one of an open conversation, and a menu can ask for one as none is.
	if p.convs.byID[p.convs.selected.Peek()] == nil {
		return
	}
	p.inspection.Set(target)
	p.showOnly(paneInspection)
}

func (p *panes) collapseInspection() {
	p.inspection.Set(inspectionTarget{})
}

// ToggleContext opens Context from the conversation or another card.
// Invoking it again returns to the conversation.
func (a *App) ToggleContext() {
	if a.panes.inspection.Peek().card == cardContext {
		a.panes.collapseInspection()
		return
	}
	a.panes.openContextAt("")
}

func (a *App) contextKeys() {
	a.prefs.keys["context"].bind(a.ToggleContext)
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
