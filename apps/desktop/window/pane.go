package window

import "github.com/egoist/mygo/ui"

// paneKind is what kind of view shows under the header.
type paneKind int

const (
	// paneBody is the conversation with the dock under it.
	paneBody paneKind = iota
	// paneSettings is the Settings view.
	paneSettings
	// paneInspection is the view of an expanded card.
	paneInspection
	// paneWorkspace is the view of a named Workspace.
	paneWorkspace
	// paneSearch is the search of every conversation.
	paneSearch
)

// pane is what stands under the header: a kind of view, with which page, card
// or Workspace it shows. The zero pane is the conversation.
type pane struct {
	kind   paneKind
	page   settingsPage
	target inspectionTarget
	space  *spacePage
}

// panes keeps the one pane that stands under the header. To show a pane is to
// let go of the one before it, and nothing else: the text of the search, the
// rules typed into a Workspace, the Overview beside the conversation and the
// find field over it stay with their owners.
type panes struct {
	// now is written by stand alone.
	now   *ui.Signal[pane]
	convs *conversations
	// page is the page Settings open on: the last one that showed.
	page settingsPage
}

// newPanes returns the panes with the conversation in its place.
func newPanes(convs *conversations) *panes {
	return &panes{now: ui.NewSignal(pane{}), convs: convs}
}

// shown says what kind of view shows. A binding that calls it follows the
// choice.
func (p *panes) shown() paneKind { return p.now.Get().kind }

// on is a binding that says whether a view of a kind shows.
func (p *panes) on(kind paneKind) func() bool {
	return func() bool { return p.shown() == kind }
}

// onPage reports whether the view shows a page of Settings, or one that the
// page leads to. A binding that calls it follows the choice.
func (p *panes) onPage(page settingsPage) bool {
	now := p.now.Get()
	return now.kind == paneSettings && now.page.listed() == page
}

func (p *panes) stand(next pane) { p.now.Set(next) }

// close goes back to the conversation.
func (p *panes) close() { p.stand(pane{}) }

// showPage shows a page of Settings.
func (p *panes) showPage(page settingsPage) {
	p.page = page.listed()
	p.stand(pane{kind: paneSettings, page: page})
}

// showSpace shows the view of a Workspace.
func (p *panes) showSpace(page *spacePage) { p.stand(pane{kind: paneWorkspace, space: page}) }

// showSearch shows the search of every conversation.
func (p *panes) showSearch() { p.stand(pane{kind: paneSearch}) }

// showInspection expands a card of the open conversation.
func (p *panes) showInspection(target inspectionTarget) {
	// [CONTRACT] an expanded view is one of an open conversation, and a menu can ask for one as none is.
	if p.convs.byID[p.convs.selected.Peek()] == nil {
		return
	}
	p.stand(pane{kind: paneInspection, target: target})
}

// showContext expands the Context at an item of the conversation, or at its
// head for "".
func (p *panes) showContext(item string) {
	p.showInspection(inspectionTarget{card: cardContext, item: item})
}
