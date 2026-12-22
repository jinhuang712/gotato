package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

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

// contextOf is the Context of the conversation's last request. What reads
// it runs again only when the Context changes, not on every Event.
func contextOf(cv *conversation) *ui.Memo[timeline.Context] {
	return ui.NewMemo(func() timeline.Context { return cv.state().Context() })
}

func (a *App) contextProfile(cv *conversation, preview *ui.Signal[bool], target string) {
	ui.Show(preview.Get, func() {
		a.inspectionPage(func() {
			ui.Show(cv.read.Get, func() {
				ui.Show(func() bool { return a.inspectionBusy(cv) }, func() {
					a.label("Preview available when the task finishes.")
				}, func() { a.followMessages(cv) })
			}, func() { a.label("Loading conversation") })
		})
	})
	pagePane(ui.ScrollView().Hidden(preview.Get), ui.NewScrollState()).Children(func() {
		panel := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(contextMaxWidth), s.Margin(0, s.AutoMargin), s.Padding(contextGap, contextPad, contextPad, contextPad), s.Gap(contextGap))
		width := panel.Size()
		panel.Children(func() {
			ctx := contextOf(cv)
			limits := ui.NewMemo(a.contextLimits)
			rows := &inspectionRows{open: make(map[string]*ui.Signal[bool]), target: target}
			if target != "" {
				rows.row("history").Set(true)
				rows.row(target).Set(true)
			}
			a.capacity(ctx, limits, rows)
			a.contextColumns(cv, ctx, limits, rows, func() bool { return width.Get().Width >= contextColumns })
		})
	})
}

func (a *App) contextColumns(cv *conversation, ctx ui.Reader[timeline.Context], limits ui.Reader[contextLimits], rows *inspectionRows, wide func() bool) {
	ui.DynamicOn(wide, func(columns bool) {
		left := func() { a.breakdown(cv, ctx, rows) }
		below := func() { a.compactionPanel(cv, limits, rows) }
		right := func() { a.segmentPanel(cv, ctx, rows) }
		if !columns {
			left()
			right()
			below()
			return
		}
		col := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(contextGap))
		ui.Row().Style(s.Gap(contextColumnGap), s.Align(s.Start)).Children(func() {
			ui.Column().Style(col).Children(func() { left(); below() })
			ui.Column().Style(col).Children(right)
		})
	})
}
