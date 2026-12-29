package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appearancePage builds the person's choices of the window's look, each a
// row of the page whose ways are marks with their names, applied and kept
// at once.
func (a *App) appearancePage() {
	settingsBlock("appearance", func() {
		for _, s := range lookSettings {
			a.lookChoice(s)
		}
	})
}

// lookChoice builds one setting of how the window looks as a row of its
// page: its name on the left, and on the right its values as a segmented
// control whose thumb slides to the one chosen. They share its width evenly.
func (a *App) lookChoice(s setting) {
	controlRow(s.name, s.title, func() {
		chosen := a.prefs.chosen(s)
		seg := segmentFrame(chosen)
		size := seg.Group.Size()
		icons := func() bool { return !under(size.Get().Width, markControlWidth) }
		seg.Group.Key(s.name+"-ways").Style(style.Width(markControlWidth), style.MaxWidth(style.Fill)).Children(func() {
			for i, c := range s.choices {
				markSegment(seg.Segment(), s.name, c.label, func() bool { return chosen.Get() == i }, func() { ui.Show(icons, c.mark) })
			}
		})
	})
}

// iconMark is a mark that is an icon.
func iconMark(svg *ui.SVG) func() {
	return func() {
		ui.Icon(svg).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
	}
}

// The sizes of the letter that marks each text size, in points.
const (
	letterSmall = 10
	letterUsual = 13
	letterLarge = 16.5
)

// letterOf is a mark that is a letter of a size.
func letterOf(size float32) func() {
	return func() {
		ui.Text("A").Style(style.FontSize(size), style.FontWeight(weightMedium), style.SingleLine(true))
	}
}

// The marks of the themes, of the ways of long code lines, and of the detail
// levels: a call's line, the line with its target, and the line over the
// block it unfolds.
var (
	iconDetailBrief   = icon(`<path d="M2.5 8h7"/>`)
	iconDetailDefault = icon(`<path d="M2.5 8h5M10 8h3.5"/>`)
	iconDetailVerbose = icon(`<path d="M2 3h8"/><rect x="4" y="6" width="10" height="8" rx="1.5"/>`)
	iconSun           = icon(`<circle cx="8" cy="8" r="2.7"/><path d="M8 1.8v1.4M8 12.8v1.4M1.8 8h1.4M12.8 8h1.4M3.6 3.6l1 1M11.4 11.4l1 1M3.6 12.4l1-1M11.4 4.6l1-1"/>`)
	iconMoon          = icon(`<path d="M13.2 9.7A5.4 5.4 0 0 1 6.3 2.8a5.5 5.5 0 1 0 6.9 6.9z"/>`)
	iconScroll        = icon(`<path d="M2 5h6.5M2 8h8M2 11h5"/><path d="M11.5 8h2.5M12.6 6.4 14.2 8l-1.6 1.6"/>`)
	iconWrap          = icon(`<path d="M2.5 4.5h11M2.5 8h8.6a2.1 2.1 0 0 1 0 4.2H8.4"/><path d="m9.9 10.7-1.5 1.5 1.5 1.5"/><path d="M2.5 12.2h3"/>`)
)
