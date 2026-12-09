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
	// segmentedWidth is the width of every segmented control of a page, so
	// that they line up.
	segmentedWidth = 252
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
	},
}

// appearancePage builds the person's choices of the window's look, each
// applied and kept at once.
func (a *App) appearancePage() {
	a.group("appearance", func() {
		a.controlRow("theme", "Theme", func() {
			a.segmented(themes, func(p *Prefs) *string { return &p.Theme }, "System", "Light", "Dark")
		})
		a.controlRow("size", "Text size", func() {
			a.segmented(textSizes, func(p *Prefs) *string { return &p.TextSize }, "Small", "Default", "Large")
		})
		a.controlRow("wrap", "Wrap long code lines", func() {
			a.prefSwitch("wrap-switch", "Wrap long code lines", func(p *Prefs) *bool { return &p.WrapCode })
		})
	})
}

// prefSwitch builds a switch that shows the preference field gives and sets it
// as the person turns it. label names it for a screen reader.
func (a *App) prefSwitch(key, label string, field func(p *Prefs) *bool) {
	value := func(p Prefs) bool { return *field(&p) }
	on := ui.NewSignal(value(a.prefs.Peek()))
	ui.Watch(func() bool { return value(a.prefs.Get()) }, func(v, _ bool) { on.Set(v) })
	ui.Watch(on.Get, func(v, _ bool) {
		if p := a.prefs.Peek(); *field(&p) != v {
			*field(&p) = v
			a.setPrefs(p)
		}
	})
	a.onOff(key, on, label)
}

// segmented builds a segmented control over values, with one label each,
// that shows the preference field gives and sets it to the value the person
// picks.
func (a *App) segmented(values []string, field func(p *Prefs) *string, labels ...string) {
	index := func(p Prefs) int { return max(slices.Index(values, *field(&p)), 0) }
	i := ui.NewSignal(index(a.prefs.Peek()))
	ui.Watch(func() int { return index(a.prefs.Get()) }, func(v, _ int) { i.Set(v) })
	ui.Watch(i.Get, func(v, _ int) {
		if p := a.prefs.Peek(); *field(&p) != values[v] {
			*field(&p) = values[v]
			a.setPrefs(p)
		}
	})
	ui.Segmented(i, labels...).FillEqually().Style(style.FontSize(sizeUI), style.Width(segmentedWidth))
}

// shortcutsPage lists every key the window takes: the action on the left
// and its keys on the right.
func (a *App) shortcutsPage() {
	for g, group := range shortcutGroups {
		a.group("keys"+string(rune('a'+g)), func() {
			for _, s := range group {
				ui.Row().Key(s.action).Style(style.MinHeight(settingRowHeight), style.Padding(settingRowPad, 0, settingRowPad, 0), style.Gap(gapLoose*2)).Children(func() {
					ui.Text(s.action).Style(style.FontSize(sizeUI), style.Grow(1), style.MinWidth(0))
					a.keycaps(s.keys)
				})
			}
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
