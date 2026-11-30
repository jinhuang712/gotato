package window

import (
	"slices"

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
		{"Sidebar", []string{"⌘", "\\"}},
		{"Overview", []string{"⌘", "I"}},
		{"Context", []string{"⇧", "⌘", "I"}},
		{"Find in the conversation", []string{"⌘", "F"}},
		{"Jump to the end", []string{"⌘", "↓"}},
		{"Settings", []string{"⌘", ","}},
	},
}

// appearancePage builds the person's choices of the window's look, each
// applied and kept at once.
func (a *App) appearancePage(c *ui.Context) {
	a.group(c, "appearance", func() {
		a.controlRow(c, "theme", "Theme", func() {
			if i, ok := a.segmented(c, themes, a.prefs.Theme, "System", "Light", "Dark"); ok {
				p := a.prefs
				p.Theme = themes[i]
				a.setPrefs(p)
			}
		})
		a.controlRow(c, "size", "Text size", func() {
			if i, ok := a.segmented(c, textSizes, a.prefs.TextSize, "Small", "Default", "Large"); ok {
				p := a.prefs
				p.TextSize = textSizes[i]
				a.setPrefs(p)
			}
		})
		a.controlRow(c, "wrap", "Wrap long code lines", func() {
			on := a.prefs.WrapCode
			ui.Switch(c.Key("wrap-switch"), &on).Label("Wrap long code lines")
			if on != a.prefs.WrapCode {
				p := a.prefs
				p.WrapCode = on
				a.setPrefs(p)
			}
		})
	})
}

// segmented builds a segmented control over values, with one label each,
// and reports the index the person picked when it is not the current one.
func (a *App) segmented(c *ui.Context, values []string, current string, labels ...string) (int, bool) {
	i := max(slices.Index(values, current), 0)
	was := i
	ui.Segmented(c, &i, labels...).FontSize(sizeUI).FillEqually().Width(segmentedWidth)
	return i, i != was
}

// shortcutsPage lists every key the window takes: the action on the left
// and its keys on the right.
func (a *App) shortcutsPage(c *ui.Context) {
	for g, group := range shortcutGroups {
		a.group(c, "keys"+string(rune('a'+g)), func() {
			for _, s := range group {
				ui.Row(c.Key(s.action)).MinHeight(settingRowHeight).PaddingY(settingRowPad).Gap(gapLoose * 2).Children(func() {
					ui.Text(c, s.action).FontSize(sizeUI).Grow(1).MinWidth(0)
					a.keycaps(c, s.keys)
				})
			}
		})
	}
}

// keycaps builds the keys of a shortcut as small filled caps.
func (a *App) keycaps(c *ui.Context, keys []string) {
	ui.Row(c).Shrink(0).Gap(capGap).Children(func() {
		for _, k := range keys {
			ui.Box(c).Height(capHeight).MinWidth(capHeight).PaddingX(capPad).Center().Radius(capRadius).
				Background(a.look.fill2).Children(func() {
				ui.Text(c, k).FontSize(sizeCaption).TextColor(a.look.text2).SingleLine()
			})
		}
	})
}
