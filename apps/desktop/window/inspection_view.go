package window

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	contextMotion = s.Of(
		s.Enter(s.X(contextReveal), s.Opacity(contextFromOpacity)),
		s.Exit(s.X(contextReveal), s.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: foldMotion, ExitDuration: panelExitTime, Opacity: true, Pose: true}),
	)
	contextEye  = icon(`<path d="M1.4 8C3 5 5.2 3.2 8 3.2S13 5 14.6 8C13 11 10.8 12.8 8 12.8S3 11 1.4 8z"/><circle cx="8" cy="8" r="2.1"/>`)
	contextBack = icon(`<path d="M10 3 5 8l5 5"/>`)
)

// chartView is an expanded card with its own state, as those made of charts.
type chartView interface {
	// page builds the view under the header, and notesButton its button there.
	page()
	notesButton()
	// dismiss closes what stands open in the view. It reports false when
	// nothing does.
	dismiss() bool
}

// chartView is the view of a card that has its own state, nil for another card.
func (a *App) chartView(cv *conversation, card string) chartView {
	switch card {
	case cardCost:
		return a.newCostView(cv)
	case cardCache:
		return a.newCacheView()
	case cardSpeed:
		return a.newSpeedView()
	case cardProgress:
		return a.newProgressView()
	case cardTasks:
		return a.newTasksView(cv)
	}
	return nil
}

// contextView occupies the conversation and Overview. The conversation stays
// mounted underneath, retaining its draft, selection and scroll position.
func (a *App) contextView(cv *conversation, target inspectionTarget) {
	preview := ui.NewSignal(false)
	charts := a.chartView(cv, target.card)
	a.keys["escape"].bind(func() {
		if preview.Peek() {
			preview.Set(false)
			return
		}
		if charts == nil || !charts.dismiss() {
			a.collapseInspection()
		}
	})
	if _, known := a.sizeOf(a.model()); target.card == cardContext && !known && a.sizes.asks == 0 && a.cfg.Backend != nil {
		a.readSizes(a.cfg.Backend.SoftCeilings)
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(contextInset), s.Background(a.look.fill)).Children(func() {
		ui.Column().Key("context-window").Style(contextMotion, s.Grow(1), s.MinHeight(0), s.Background(a.look.canvas), s.Radius(radiusComposer), s.Overflow(s.Clip)).Children(func() {
			a.inspectionHeader(preview, target.card, cv, charts)
			switch {
			case target.card == cardContext:
				a.contextProfile(cv, preview, target.item)
			case charts != nil:
				charts.page()
			default:
				a.expandedCard(cv, target.card)
			}
		})
	})
}

func (a *App) inspectionHeader(preview *ui.Signal[bool], card string, cv *conversation, charts chartView) {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().DragWindow().Style(s.Height(contextHeaderHeight), s.NoShrink(true), s.Gap(gapLoose), s.Dynamic(func() s.Attr {
		left := float32(contextPad - gapTight)
		if !a.sideShown() {
			left += bar.Get().Left
		}
		return s.Padding(0, contextPad/2, 0, left)
	})).Children(func() {
		ui.Show(preview.Get, func() {
			a.textButton("context-back", messagesTitle, contextBack, nil).Label(messagesTitle).OnClick(func() { preview.Set(false) })
		}, func() {
			title, mark := "Usage", usageMark
			if card != usageTarget {
				face := a.face(cv, a.prefs.Peek().card(card))
				title, mark = cmp.Or(face.pageTitle, face.title), cardIcon(card)
			}
			a.mark(mark, a.look.text, contextMarkSize+1)
			contextHeading(title)
			a.labelOf(a.title).Style(s.MinWidth(0), s.Margin(0, 0, 0, gapTight))
		})
		ui.Spacer()
		if card == cardContext {
			ui.Show(func() bool { return !preview.Get() }, func() {
				a.textButton("context-messages", "Preview", contextEye, nil).Label(messagesTitle).Tooltip(messagesTitle).OnClick(func() { preview.Set(true) })
			})
		}
		if charts != nil {
			charts.notesButton()
		}
		switch card {
		case cardContext, usageTarget, cardCost, cardCache, cardSpeed:
			a.iconButton("copy-context", iconCopy, "Copy report as JSON").OnClick(func() { c.WriteClipboard(a.contextJSON(cv)) })
		}
		a.iconButton("collapse-context", iconCollapse, "Collapse to card").OnClick(a.collapseInspection)
	})
}

func (a *App) expandedCard(cv *conversation, card string) {
	if card == usageTarget {
		a.wideInspection(func() { a.usageSection(cv) })
		return
	}
	details := a.face(cv, a.prefs.Peek().card(card)).details
	switch card {
	case cardMCP:
		details()
	case cardFiles:
		ui.Column().Style(inspectionColumn, s.When(a.hasDiffs, s.MaxWidth(contextMaxWidth)), s.Grow(1), s.MinHeight(0)).Children(details)
	default:
		// The lists own their scroll position and fill the available height.
		ui.Column().Style(inspectionColumn, s.Grow(1), s.MinHeight(0)).Children(details)
	}
}
