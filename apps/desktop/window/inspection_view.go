package window

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var contextMotion = s.Of(
	s.Enter(s.X(contextReveal), s.Opacity(contextFromOpacity)),
	s.Exit(s.X(contextReveal), s.Opacity(0)),
	ui.Animate(&ui.Transition{Animation: foldMotion, ExitDuration: panelExitTime, Opacity: true, Pose: true}),
)

// chartView is an expanded card with its own state, as those made of charts.
type chartView interface {
	// page builds the view under the header.
	page()
	// dismiss closes what stands open in the view. It reports false when
	// nothing does.
	dismiss() bool
}

// withNotes is a chartView that says how it measures. notesButton builds the
// button of the header that opens the notes.
type withNotes interface{ notesButton() }

// withPreview is a chartView that a preview can take the place of. heading
// builds the way back in place of the title while it does, and previewButton
// the way there.
type withPreview interface {
	heading(title func())
	previewButton()
}

// chartView is the view of a card that has its own state, nil for another card.
func (a *App) chartView(cv *conversation, target inspectionTarget) chartView {
	switch target.card {
	case cardContext:
		return a.newContextPage(cv, target.item)
	case cardCost:
		return newCostView(a.kit, a.daemon, a.now, &a.usage, cv)
	case cardCache:
		return newCacheView(a.kit, a.now, a.popups, &a.usage)
	case cardSpeed:
		return newSpeedView(a.kit, a.now, &a.usage)
	case cardProgress:
		return newProgressView(a.kit, a.convs, a.now)
	case cardTasks:
		return newTasksView(a.kit, a.daemon, &a.taskCard, cv)
	}
	return nil
}

// contextView occupies the conversation and Overview. The conversation stays
// mounted underneath, retaining its draft, selection and scroll position.
func (a *App) contextView(cv *conversation, target inspectionTarget) {
	view := a.chartView(cv, target)
	a.prefs.keys["escape"].bind(func() {
		if view == nil || !view.dismiss() {
			a.panes.collapseInspection()
		}
	})
	if _, known := a.sizes.of(a.picker.model()); target.card == cardContext && !known && a.sizes.asks == 0 && a.daemon.Backend != nil {
		a.sizes.read(a.daemon.SoftCeilings)
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(contextInset), s.Background(a.look.fill)).Children(func() {
		ui.Column().Key("context-window").Style(contextMotion, s.Grow(1), s.MinHeight(0), s.Background(a.look.canvas), s.Radius(radiusComposer), s.Overflow(s.Clip)).Children(func() {
			a.inspectionHeader(target.card, cv, view)
			if view != nil {
				view.page()
			} else {
				a.expandedCard(cv, target.card)
			}
		})
	})
}

func (a *App) inspectionHeader(card string, cv *conversation, view chartView) {
	c := ui.Current()
	bar := c.TitleBar()
	title := func() { a.inspectionTitle(card, cv) }
	ui.Row().DragWindow().Style(s.Height(contextHeaderHeight), s.NoShrink(true), s.Gap(gapLoose), s.Dynamic(func() s.Attr {
		left := float32(contextPad - gapTight)
		if !a.room.sideShown() {
			left += bar.Get().Left
		}
		return s.Padding(0, contextPad/2, 0, left)
	})).Children(func() {
		previewed, ok := view.(withPreview)
		if ok {
			previewed.heading(title)
		} else {
			title()
		}
		ui.Spacer()
		if ok {
			previewed.previewButton()
		}
		if noted, ok := view.(withNotes); ok {
			noted.notesButton()
		}
		switch card {
		case cardContext, usageTarget, cardCost, cardCache, cardSpeed:
			a.iconButton("copy-context", iconCopy, "Copy report as JSON").OnClick(func() { c.WriteClipboard(a.contextJSON(cv)) })
		}
		a.iconButton("collapse-context", iconCollapse, "Collapse to card").OnClick(a.panes.collapseInspection)
	})
}

// inspectionTitle names the card, and the conversation beside it.
func (a *App) inspectionTitle(card string, cv *conversation) {
	title, mark := "Usage", usageMark
	if card != usageTarget {
		face := a.cards.face(cv, a.prefs.Peek().card(card))
		title, mark = cmp.Or(face.pageTitle, face.title), cardIcon(card)
	}
	a.mark(mark, a.look.text, contextMarkSize+1)
	contextHeading(title)
	a.labelOf(a.title).Style(s.MinWidth(0), s.Margin(0, 0, 0, gapTight))
}

func (a *App) expandedCard(cv *conversation, card string) {
	if card == usageTarget {
		a.wideInspection(func() { a.usageSection(cv) })
		return
	}
	details := a.cards.face(cv, a.prefs.Peek().card(card)).details
	switch card {
	case cardMCP:
		details()
	case cardFiles:
		ui.Column().Style(inspectionColumn, s.When(a.files.hasDiffs, s.MaxWidth(contextMaxWidth)), s.Grow(1), s.MinHeight(0)).Children(details)
	default:
		// The lists own their scroll position and fill the available height.
		ui.Column().Style(inspectionColumn, s.Grow(1), s.MinHeight(0)).Children(details)
	}
}
