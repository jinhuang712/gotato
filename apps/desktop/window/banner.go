package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// lineStartFailed is the line over the composer while the Daemon is gone
// and a new one did not start.
const lineStartFailed = "The Daemon stopped and a new one did not start. Trying again."

// lineReconnecting is the line over the composer while the connection to the
// Daemon is being made again.
const lineReconnecting = "Reconnecting. Your draft is kept."

// bannerLine is the one line over the composer that says what is wrong, and
// whether it is a problem of the last message, shown in red, or a state of
// the link, shown in gray.
type bannerLine struct {
	text string
	bad  bool
}

// banner builds the bannerLine over the composer while there is one. It
// blocks nothing.
func (a *App) banner() {
	lineBlock(ui.NewMemo(func() bannerLine { return a.bannerText(a.convs.current()) }))
}

// lineBlock builds a bannerLine as a block with its icon, while it has a text.
func lineBlock(line *ui.Memo[bannerLine]) {
	ui.Show(func() bool { return line.Get().text != "" }, func() {
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start), s.Padding(noticePadY, blockPad), s.Radius(radiusBlock), s.TextColor(colors.text2), s.Background(colors.fill),
			s.When(func() bool { return line.Get().bad }, s.TextColor(colors.bad), s.Background(colors.badSoft))).
			Children(func() {
				ui.Show(func() bool { return line.Get().bad }, lineIcon(iconAlert), lineIcon(iconReconnect))
				ui.Text(func() string { return line.Get().text }).Selectable().Style(s.FontSize(sizeCaption), s.Grow(1), s.MinWidth(0))
			})
	})
}

// lineIcon builds the icon before a bannerLine, in the color of its text.
func lineIcon(svg *ui.SVG) func() {
	return func() {
		ui.Icon(svg).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
	}
}

// bannerText is the bannerLine of a conversation, or of a new one when cv
// is nil: what the last message could not do, that the Daemon does not answer,
// or why the conversation could not be read, which a Daemon that is gone
// explains. A binding that calls it follows what it reads.
func (a *App) bannerText(cv *conversation) bannerLine {
	switch {
	case cv != nil && cv.problem.Get() != "":
		return bannerLine{cv.problem.Get(), true}
	case a.problem.Get() != "":
		return bannerLine{a.problem.Get(), true}
	case a.link.Get() == linkStartFailed:
		return bannerLine{text: lineStartFailed}
	case a.link.Get() != linkUp:
		return bannerLine{text: lineReconnecting}
	case cv != nil && cv.unread.Get() != "":
		return bannerLine{cv.unread.Get(), true}
	case cv != nil && cv.down.Get():
		return bannerLine{text: lineReconnecting}
	}
	return bannerLine{}
}
