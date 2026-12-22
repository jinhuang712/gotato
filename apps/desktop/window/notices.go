package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// noticePillPadY is the room over and under the text of a centered notice
// pill, in points.
const noticePillPadY = gapTight - 2

// noticeIcon returns the quiet icon for a centered notice pill.
func noticeIcon(kind string) *ui.SVG {
	if kind == core.NoticeTimeAway {
		return clockIcon
	}
	return iconAbout
}

// notice builds a centered pill: something the conversation was told that
// nobody typed, with a quiet icon saying whether time passed or another notice
// arrived.
func (a *App) notice(it *timeline.Item) {
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(gapTight), s.Padding(noticePillPadY, bubblePadX), s.Radius(radiusBlock), s.Background(a.look.fill), s.TextColor(a.look.text2)).Children(func() {
			a.mark(noticeIcon(it.NoticeKind), a.look.muted, noticePillIcon)
			ui.Text(it.Text).Style(s.FontSize(sizeCaption), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
	})
}

// runEnd builds what is said when a Run did not complete: a quiet line for
// a Run the person stopped, and a red block that says why one failed, with
// what the provider answered.
func (a *App) runEnd(it *timeline.Item) {
	if it.Status == core.RunStatusCanceled {
		a.rule("Stopped")
		return
	}
	text := failureText(contract.LastRun{Status: string(it.Status), Error: string(it.Cause)})
	if it.Error != "" {
		text += "\n" + it.Error
	}
	ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start), s.Padding(gapLoose, bubblePadX), s.Radius(radiusBlock), s.TextColor(a.look.bad), s.Background(a.look.badSoft)).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
		ui.Text(text).Selectable().Style(s.FontSize(sizeUI), s.Grow(1), s.MinWidth(0))
	})
}
