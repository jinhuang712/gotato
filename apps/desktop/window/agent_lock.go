package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file is what a person sees of a sub-agent that the Agent locked as it started
// it: its reply answers its task alone, so it takes no messages. A person reads its
// conversation, and pauses or stops it.

// The sizes of the line in the place of the composer, in points.
const (
	lockLineTall = 46
	lockIconSize = 16
)

// locked reports whether the open conversation takes no messages. A binding that calls
// it follows which one is open, and the lists of the sub-agents.
func (c *conversations) locked() bool {
	info, _, _ := c.agentOf(c.selected.Get())
	return info.Locked
}

// followLock gives the keyboard back to the composer as it comes back, since nothing
// that is hidden takes it.
func (c *composerView) followLock() {
	now := ui.Current()
	ui.Watch(c.a.convs.locked, func(locked, _ bool) {
		if !locked {
			now.Post(c.a.draft.focus)
		}
	})
}

// lockLine builds what stands in the place of the composer of a locked sub-agent: why
// there is none, and Stop while it works.
func (c *composerView) lockLine() {
	line := ui.Row().Key("locked").Style(s.Height(lockLineTall), s.Padding(0, (lockLineTall-sendSize)/2, 0, composerPadSide), s.Gap(gapLoose), s.Align(s.Center))
	floating(line, radiusComposer).Children(func() {
		iconIn(iconLock, colors.muted, lockIconSize)
		ui.Text("The Agent locked this sub-agent, so it takes no messages").Style(s.FontSize(sizeUI), s.TextColor(colors.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Show(c.a.convs.running, c.stopButton)
	})
}
