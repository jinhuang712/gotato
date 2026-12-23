package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appearancePage builds the person's choices of the window's look, each a
// row of the page whose ways are marks with their names, applied and kept
// at once.
func (a *App) appearancePage() {
	theme := func(p *Prefs) *string { return &p.Theme }
	size := func(p *Prefs) *string { return &p.TextSize }
	detail := func(p *Prefs) *string { return &p.Detail }
	a.settingsBlock("appearance", func() {
		a.lookChoice("theme", "Theme", lookWays{[]string{"System", "Light", "Dark"}, a.prefIs(themes, theme), a.prefTo(themes, theme),
			iconMark(iconTheme, iconSun, iconMoon)})
		a.lookChoice("size", "Text size", lookWays{[]string{"Small", "Default", "Large"}, a.prefIs(textSizes, size), a.prefTo(textSizes, size), sizeMark})
		a.lookChoice("wrap", "Long code lines", lookWays{[]string{"Scroll", "Wrap"}, a.wraps, a.wrapTo, iconMark(iconScroll, iconWrap)})
		a.lookChoice("detail", "Tool calls", lookWays{[]string{"Brief", "Default", "Verbose"}, a.prefIs(details, detail), a.prefTo(details, detail),
			iconMark(iconDetailBrief, iconDetailDefault, iconDetailVerbose)})
	})
}

// iconMark builds a way's mark from an icon.
func iconMark(icons ...*ui.SVG) func(i int) {
	return func(i int) {
		ui.Icon(icons[i]).Style(style.Width(iconSize), style.Height(iconSize), style.NoShrink(true))
	}
}

// letterSizes are the sizes of the letter that marks each text size, in
// points.
var letterSizes = [...]float32{10, 13, 16.5}

// sizeMark builds the mark of a text size: a letter at that size.
func sizeMark(i int) {
	ui.Text("A").Style(style.FontSize(letterSizes[i]), style.FontWeight(style.Weight(weightMedium)), style.SingleLine(true))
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

// wraps reports whether the way at index i of the long code lines, to
// scroll or to wrap, is the one chosen.
func (a *App) wraps(i int) bool { return a.prefs.Get().WrapCode == (i == 1) }

// wrapTo chooses the way at index i of the long code lines.
func (a *App) wrapTo(i int) {
	if p := a.prefs.Peek(); p.WrapCode != (i == 1) {
		p.WrapCode = i == 1
		a.prefs.keep(p)
	}
}

// prefIs reports whether the preference field gives holds the value at an
// index of values; the first value stands for one it does not know.
func (a *App) prefIs(values []string, field func(p *Prefs) *string) func(i int) bool {
	return func(i int) bool {
		p := a.prefs.Get()
		return max(slices.Index(values, *field(&p)), 0) == i
	}
}

// prefTo sets the preference field gives to the value at an index of values.
func (a *App) prefTo(values []string, field func(p *Prefs) *string) func(i int) {
	return func(i int) {
		if p := a.prefs.Peek(); *field(&p) != values[i] {
			*field(&p) = values[i]
			a.prefs.keep(p)
		}
	}
}
