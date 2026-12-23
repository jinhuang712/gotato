package window

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of an expanded view, in points.
const (
	// inspectionPad is the room beside a page, inspectionGap the room over it and
	// between two parts, and inspectionMost the width a wide one takes at most.
	inspectionPad  = 28
	inspectionGap  = 34
	inspectionMost = 950
	// inspectionInset is the room around the view, and in a row that reaches past
	// its column.
	inspectionInset    = 7
	inspectionHeadTall = 51
	// headingSize is the text of the heading of a page and of a part of it.
	headingSize = 14
	// inspectionSlide is how far a view comes in from, and inspectionFaint how
	// much of it shows as it begins to.
	inspectionSlide = 20
	inspectionFaint = 0.3
)

// inspectionMotion is how an expanded view comes in and goes.
var inspectionMotion = s.Of(
	s.Enter(s.X(inspectionSlide), s.Opacity(inspectionFaint)),
	s.Exit(s.X(inspectionSlide), s.Opacity(0)),
	ui.Animate(&ui.Transition{Animation: foldMotion, ExitDuration: panelExitTime, Opacity: true, Pose: true}),
)

// chartView is an expanded card.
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

// cardPage is what a click on a card opens: its title when that is another one
// than the card's, whether the header offers the report of the Context, and the
// view.
type cardPage struct {
	title   string
	icon    *ui.SVG
	reports bool
	view    func(a *App, cv *conversation, item string) chartView
}

// pageOf is the page of a card, or that of all the requests, which has no card.
func pageOf(card string) cardPage {
	if card == usageTarget {
		return cardPage{title: "Usage", icon: iconUsage, reports: true, view: func(a *App, _ *conversation, _ string) chartView {
			return plainPage(func() { inspectionPage(inspectionMost, a.usageSection) })
		}}
	}
	kind := cardOf(card)
	page := kind.page
	page.title, page.icon = cmp.Or(page.title, kind.title), kind.icon
	return page
}

// plainPage is a page with nothing in it that Escape closes first.
type plainPage func()

func (p plainPage) page()       { p() }
func (plainPage) dismiss() bool { return false }

// listPage is a plainPage of a list, which owns its scroll position and fills the
// height there is.
func listPage(build func(), look ...s.Attr) plainPage {
	return func() {
		ui.Column().Style(inspectionColumn, s.Of(look...), s.Grow(1), s.MinHeight(0)).Children(build)
	}
}

// inspectionView builds an expanded card over the conversation and the
// Overview. The conversation stays mounted underneath, retaining its draft,
// selection and scroll position.
func (a *App) inspectionView(target inspectionTarget) {
	cv := a.convs.current()
	page := pageOf(target.card)
	view := page.view(a, cv, target.item)
	a.prefs.keys[shortcutEscape].bind(func() {
		if !view.dismiss() {
			a.panes.close()
		}
	})
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(inspectionInset), s.Background(a.look.fill)).Children(func() {
		ui.Column().Key("context-window").Style(inspectionMotion, s.Grow(1), s.MinHeight(0), s.Background(a.look.canvas), s.Radius(radiusComposer), s.Overflow(s.Clip)).Children(func() {
			a.inspectionHeader(page, cv, view)
			view.page()
		})
	})
}

func (a *App) inspectionHeader(page cardPage, cv *conversation, view chartView) {
	c := ui.Current()
	bar := c.TitleBar()
	title := func() { a.inspectionTitle(page) }
	ui.Row().DragWindow().Style(s.Height(inspectionHeadTall), s.NoShrink(true), s.Gap(gapLoose), s.Dynamic(func() s.Attr {
		left := float32(inspectionPad - gapTight)
		if !a.room.sideShown() {
			left += bar.Get().Left
		}
		return s.Padding(0, inspectionPad/2, 0, left)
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
		if page.reports {
			a.iconButton("copy-context", iconCopy, "Copy report as JSON").OnClick(func() { a.copyReport(c, cv) })
		}
		a.iconButton("collapse-context", iconCollapse, "Collapse to card").OnClick(a.panes.close)
	})
}

// inspectionTitle names the page, and the conversation beside it.
func (a *App) inspectionTitle(page cardPage) {
	a.mark(page.icon, a.look.text, contextMarkSize+1)
	heading(page.title)
	a.labelOf(a.title).Style(s.MinWidth(0), s.Margin(0, 0, 0, gapTight))
}
