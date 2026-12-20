package window

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a keycap, in points.
const (
	// capHeight is the height of a keycap and its least width, capPad the
	// room beside a longer label, and capGap the room between two caps.
	capHeight = 22
	capPad    = 6
	capGap    = 4
	// capRadius rounds a keycap.
	capRadius = 5
)

// shortcut is one thing a key does, with its keys, one to a cap.
type shortcut struct {
	action string
	keys   []string
}

// shortcutGroups are what the window's keys do: the keys of the composer,
// then those of the window.
var shortcutGroups = [][]shortcut{
	{
		{"Send", []string{"↩"}},
		{"New line", []string{"⇧", "↩"}},
		{"Send when the task ends", []string{"⌘", "↩"}},
		{"Interrupt and send", []string{"⌥", "."}},
	},
	{
		{"Stop, close a panel, or leave Settings", []string{"esc"}},
		{"Stop Run", []string{"⌘", "."}},
		{"New conversation", []string{"⌘", "N"}},
		{"Attach files", []string{"⌘", "O"}},
		{"Sidebar", []string{"⌘", "\\"}},
		{"Overview", []string{"⌘", "I"}},
		{"Context", []string{"⇧", "⌘", "I"}},
		{"Find in the conversation", []string{"⌘", "F"}},
		{"Search the conversations", []string{"⇧", "⌘", "F"}},
		{"Zoom in", []string{"⌘", "="}},
		{"Zoom out", []string{"⌘", "−"}},
		{"Actual size", []string{"⌘", "0"}},
		{"Jump to the end", []string{"⌘", "↓"}},
		{"Settings", []string{"⌘", ","}},
		{"Keyboard Shortcuts", []string{"⌘", "/"}},
	},
}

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

// lookWays are the ways one choice of the window's look can go: their
// names, whether the way at an index is the one chosen, how to choose it,
// and the mark, an icon or a letter, that stands beside its name.
type lookWays struct {
	labels []string
	chosen func(i int) bool
	pick   func(i int)
	mark   func(i int)
}

// The sizes of a segmented control of marks, in points: the height of a
// way, and the room beside its mark and name.
const (
	markSegmentHeight = 28
	markSegmentPad    = 11
)

// lookChoice builds one choice of how the window looks as a row of its
// page: its name on the left, and on the right its ways as a segmented
// control whose thumb slides to the way chosen.
func (a *App) lookChoice(key, name string, ways lookWays) {
	a.controlRow(key, name, func() {
		chosen := followWay(ways)
		seg := ui.SegmentedBase(chosen)
		seg.Group.Key(key+"-ways").Style(style.Padding(2), style.Radius(radiusPick+2), style.Background(a.look.fill)).Children(func() {
			for i, label := range ways.labels {
				a.markSegment(seg.Segment(), key, label, func() bool { return chosen.Get() == i }, func() { ways.mark(i) })
			}
		})
	})
}

// chosenWay is the index of the way chosen, the first when none is.
func (w lookWays) chosenWay() int {
	for i := range w.labels {
		if w.chosen(i) {
			return i
		}
	}
	return 0
}

// followWay returns the index of the way chosen as a signal a segmented
// control moves, which follows the preference and sets it.
func followWay(ways lookWays) *ui.Signal[int] {
	chosen := ui.NewSignal(ui.Untrack(ways.chosenWay))
	ui.Watch(ways.chosenWay, func(v, _ int) { chosen.Set(v) })
	ui.Watch(chosen.Get, func(v, _ int) {
		if !ways.chosen(v) {
			ways.pick(v)
		}
	})
	return chosen
}

// markSegment builds one way of a segmented control of marks: its mark
// and its name, over the thumb while on says so.
func (a *App) markSegment(way ui.Element, control, label string, on func() bool, mark func()) {
	way.Label(label).Style(style.Padding(0, markSegmentPad), style.Height(markSegmentHeight), style.Radius(radiusPick), style.Align(style.Center), style.Justify(style.Center),
		style.FontSize(sizeUI), style.TextColor(a.look.text2), style.Checked(style.TextColor(a.look.text), underWays)).
		Children(func() {
			ui.Show(on, a.segmentThumb(control))
			ui.Row().Style(style.Gap(gapTight), style.Align(style.Center)).Children(func() {
				mark()
				ui.Text(label).Style(style.SingleLine(true))
			})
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
		a.setPrefs(p)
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
			a.setPrefs(p)
		}
	}
}

// shortcutGroupNames name the groups of shortcutGroups.
var shortcutGroupNames = [...]string{"Composer", "Window"}

// shortcutsPage lists every key the window takes, in a block for each
// group under its name: the action on the left and its keys on the right.
func (a *App) shortcutsPage() {
	for g, group := range shortcutGroups {
		ui.Column().Key(shortcutGroupNames[g]).Children(func() {
			a.partLabel(shortcutGroupNames[g])
			a.settingsBlock("keys", func() {
				for _, s := range group {
					ui.Row().Key(s.action).Style(style.MinHeight(settingRowHeight), style.Padding(settingRowPad, 0, settingRowPad, 0), style.Gap(gapLoose*2)).Children(func() {
						ui.Text(s.action).Style(style.FontSize(sizeUI), style.Grow(1), style.MinWidth(0))
						a.keycaps(s.keys)
					})
				}
			})
		})
	}
}

// keycaps builds the keys of a shortcut as small filled caps.
func (a *App) keycaps(keys []string) {
	ui.Row().Style(style.NoShrink(true), style.Gap(capGap)).Children(func() {
		for _, k := range keys {
			ui.Box().Style(style.Height(capHeight), style.MinWidth(capHeight), style.Padding(0, capPad, 0, capPad), style.Align(style.Center), style.Justify(style.Center), style.Radius(capRadius), style.Background(a.look.fill2)).Children(func() {
				ui.Text(k).Style(style.FontSize(sizeCaption), style.TextColor(a.look.text2), style.SingleLine(true))
			})
		}
	})
}
