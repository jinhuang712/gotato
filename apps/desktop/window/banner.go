package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// lineStartFailed is the line over the composer while the Daemon is gone
// and a new one did not start.
const lineStartFailed = "The Daemon stopped and a new one did not start. Trying again."

// lineFirstStartFailed is the line over the composer when no Daemon has ever
// answered since the window opened.
const lineFirstStartFailed = "The Daemon did not start. Trying again."

// lineReconnecting is the line over the composer while the connection to the
// Daemon is being made again.
const lineReconnecting = "Reconnecting. Your draft is kept."

// The vertical bounds of a banner over the composer, in points.
const (
	bannerMaxHeight     = 110
	bannerMinTextHeight = 20
)

// bannerLine is the one line over the composer that says what is wrong, and
// whether it is a problem of the last message, shown in red, or a state of
// the link, shown in gray.
type bannerLine struct {
	text        string
	bad         bool
	dismissible bool
}

// banner builds the bannerLine over the composer while there is one. It
// blocks nothing.
func (a *App) banner() {
	line := ui.NewMemo(func() bannerLine { return a.bannerText(a.convs.current()) })
	maxH := func() float32 {
		// Fit inside the notices viewport so the centered Dismiss button stays visible.
		return min(bannerMaxHeight, max(bannerMinTextHeight, a.dockNoticesCap()-2*gapTight))
	}
	lineBlockWith(line, maxH, a.dismissBanner)
}

// dismissBanner clears the active dismissible error banner.
func (a *App) dismissBanner() {
	if cv := a.convs.currentPeek(); cv != nil && cv.problem.Peek() != "" {
		cv.problem.Set("")
		return
	}
	if a.startProblem.Peek() != "" {
		a.startProblem.Set("")
		return
	}
	if a.problem.Peek() != "" {
		a.problem.Set("")
		return
	}
	a.windowProblem.Set("")
}

// lineBlock builds a bannerLine as a block with its icon, while it has a text.
func lineBlock(line *ui.Memo[bannerLine]) {
	lineBlockWith(line, func() float32 { return bannerMaxHeight }, nil)
}

// lineBlockWith builds a height-bounded bannerLine with an optional dismiss button.
func lineBlockWith(line *ui.Memo[bannerLine], maxHeight func() float32, dismiss func()) {
	ui.Show(func() bool { return line.Get().text != "" }, func() {
		hasDismiss := func() bool { return dismiss != nil && line.Get().dismissible }
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Center), s.Padding(noticePadY, blockPad), s.Radius(radiusBlock), s.TextColor(colors.text2), s.Background(colors.fill),
			s.When(hasDismiss, s.Padding(gapTight, gapTight, gapTight, blockPad)),
			s.When(func() bool { return line.Get().bad }, s.TextColor(colors.bad), s.Background(colors.badSoft))).
			Children(func() {
				ui.Show(func() bool { return line.Get().bad }, lineIcon(iconAlert), lineIcon(iconReconnect))
				ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Dynamic(func() s.Attr { return s.MaxHeight(maxHeight()) })).Children(func() {
					ui.Text(func() string { return line.Get().text }).Selectable().Style(s.FontSize(sizeCaption))
				})
				if dismiss != nil {
					ui.Show(hasDismiss, func() {
						iconButton("dismiss-banner", iconClose, "Dismiss").Style(s.NoShrink(true)).OnClick(dismiss)
					})
				}
			})
	})
}

// lineIcon builds the icon before a bannerLine, in the color of its text.
func lineIcon(svg *ui.SVG) func() {
	return func() {
		ui.Icon(svg).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true))
	}
}

// bannerText is the bannerLine of a conversation, or of a new one when cv
// is nil: what the last message could not do, that the Daemon does not answer,
// or why the conversation could not be read, which a Daemon that is gone
// explains. A binding that calls it follows what it reads.
func (a *App) bannerText(cv *conversation) bannerLine {
	switch {
	case cv != nil && cv.problem.Get() != "":
		return bannerLine{text: cv.problem.Get(), bad: true, dismissible: true}
	case a.startProblem.Get() != "":
		return bannerLine{text: a.startProblem.Get(), bad: true, dismissible: true}
	case a.problem.Get() != "":
		return bannerLine{text: a.problem.Get(), bad: true, dismissible: true}
	case a.link.Get() == linkStartFailed:
		if *a.daemon.links == 0 {
			return bannerLine{text: lineFirstStartFailed}
		}
		return bannerLine{text: lineStartFailed}
	case a.link.Get() != linkUp:
		return bannerLine{text: lineReconnecting}
	case cv != nil && cv.unread.Get() != "":
		return bannerLine{text: cv.unread.Get(), bad: true}
	case cv != nil && cv.down.Get():
		return bannerLine{text: lineReconnecting}
	case a.windowProblem.Get() != "":
		return bannerLine{text: a.windowProblem.Get(), bad: true, dismissible: true}
	}
	return bannerLine{}
}
