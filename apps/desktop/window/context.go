package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the Context's page and of the views that share its form, in
// points. contextColumns is the width from which a page has two columns, and
// contextFromOpacity is how much a view shows as it begins to come in.
const (
	contextPad          = 28
	contextGap          = 34
	contextBar          = 10
	swatchSize          = 8
	contextColumns      = 710
	contextRowHeight    = 35
	contextRowGap       = 9
	contextInset        = 7
	contextMaxWidth     = 950
	contextHeadingSize  = 14
	contextHeaderHeight = 51
	contextMarkSize     = 16
	contextNumberWidth  = 56
	contextReveal       = 20
	contextFromOpacity  = 0.3
	contextColumnGap    = 46
)

var (
	contextEye  = icon(`<path d="M1.4 8C3 5 5.2 3.2 8 3.2S13 5 14.6 8C13 11 10.8 12.8 8 12.8S3 11 1.4 8z"/><circle cx="8" cy="8" r="2.1"/>`)
	contextBack = icon(`<path d="M10 3 5 8l5 5"/>`)
)

// contextOf is the Context of the conversation's last request. What reads
// it runs again only when the Context changes, not on every Event.
func contextOf(cv *conversation) *ui.Memo[timeline.Context] {
	return ui.NewMemo(func() timeline.Context { return cv.state().Context() })
}

// contextPage is the state of the expanded Context, which starts anew each time
// the view opens.
type contextPage struct {
	a  *App
	cv *conversation
	// preview says that the next request shows in place of the page.
	preview *ui.Signal[bool]
	ctx     *ui.Memo[timeline.Context]
	// contents is the Context piece by piece, another value only as it changes.
	contents *ui.Memo[*timeline.Contents]
	limits   *ui.Memo[contextLimits]
	rows     *inspectionRows
}

// newContextPage opens the page on a compaction of its history, or at its top
// when item is "".
func (a *App) newContextPage(cv *conversation, item string) *contextPage {
	p := &contextPage{
		a: a, cv: cv, preview: ui.NewSignal(false), ctx: contextOf(cv),
		contents: ui.NewMemo(func() *timeline.Contents { return cv.state().Contents() }),
		rows:     &inspectionRows{open: make(map[string]*ui.Signal[bool]), target: item},
	}
	p.limits = ui.NewMemo(p.limitsNow)
	if item != "" {
		p.rows.row("history").Set(true)
		p.rows.row(item).Set(true)
	}
	return p
}

// busy reports whether the history is changing, so that it can be neither
// previewed nor compacted.
func (p *contextPage) busy() bool {
	return p.a.convs.runs(p.cv.id) || p.cv.state().Compacting()
}

// dismiss goes from the preview back to the page.
func (p *contextPage) dismiss() bool {
	if !p.preview.Peek() {
		return false
	}
	p.preview.Set(false)
	return true
}

func (p *contextPage) heading(title func()) {
	ui.Show(p.preview.Get, func() {
		p.a.textButton("context-back", messagesTitle, contextBack, nil).Label(messagesTitle).OnClick(func() { p.preview.Set(false) })
	}, title)
}

func (p *contextPage) previewButton() {
	ui.Show(func() bool { return !p.preview.Get() }, func() {
		p.a.textButton("context-messages", "Preview", contextEye, nil).Label(messagesTitle).Tooltip(messagesTitle).OnClick(func() { p.preview.Set(true) })
	})
}

// page builds the preview while it is open, over the page itself, which stays
// made and keeps its scroll place.
func (p *contextPage) page() {
	ui.Show(p.preview.Get, func() { p.a.inspectionPage(p.nextRequest) })
	pagePane(ui.ScrollView().Hidden(p.preview.Get), ui.NewScrollState()).Children(func() {
		panel := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(contextMaxWidth), s.Margin(0, s.AutoMargin), s.Padding(contextGap, contextPad, contextPad, contextPad), s.Gap(contextGap))
		width := panel.Size()
		panel.Children(func() {
			p.capacity()
			p.columns(func() bool { return width.Get().Width >= contextColumns })
		})
	})
}

// nextRequest builds the preview once the history is read and settled.
func (p *contextPage) nextRequest() {
	ui.Show(p.cv.read.Get, func() {
		ui.Show(p.busy, func() {
			p.a.label("Preview available when the task finishes.")
		}, p.followMessages)
	}, func() { p.a.label("Loading conversation") })
}

func (p *contextPage) columns(wide func() bool) {
	ui.DynamicOn(wide, func(columns bool) {
		if !columns {
			p.breakdown()
			p.segmentPanel()
			p.compactionPanel()
			return
		}
		col := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(contextGap))
		ui.Row().Style(s.Gap(contextColumnGap), s.Align(s.Start)).Children(func() {
			ui.Column().Style(col).Children(func() { p.breakdown(); p.compactionPanel() })
			ui.Column().Style(col).Children(p.segmentPanel)
		})
	})
}
