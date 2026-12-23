package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shortcutGroupNames name the groups of shortcutGroups, and shortcutGroupIcons
// are their icons: the composer with its caret, and the window with its header.
var (
	shortcutGroupNames = [...]string{"Composer", "Window"}
	shortcutGroupIcons = [...]*ui.SVG{
		icon(`<rect x="2" y="4" width="12" height="8" rx="2.2"/><path d="M5 6.6v2.8"/>`),
		icon(`<rect x="2" y="3" width="12" height="10" rx="2.2"/><path d="M2 6.2h12"/>`),
	}
)

// shortcutsPage lists every key the window takes, in a block for each
// group under its name: the action on the left and its keys on the right.
func (a *App) shortcutsPage() {
	for g, group := range shortcutGroups {
		ui.Column().Key(shortcutGroupNames[g]).Style(style.Gap(partHeadGap)).Children(func() {
			a.partHeadRow(shortcutGroupIcons[g], shortcutGroupNames[g], func() {})
			a.settingsBlock("keys", func() {
				for _, s := range group {
					ui.Row().Key(s.action).Style(style.MinHeight(settingRowHeight), style.Padding(settingRowPad, 0, settingRowPad, 0), style.Gap(gapLoose*2)).Children(func() {
						ui.Text(s.action).Style(style.FontSize(sizeUI), style.Grow(1), style.MinWidth(0))
						a.keycaps(a.prefs.keys[s.id].caps())
					})
				}
			})
		})
	}
}
