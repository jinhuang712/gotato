package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shortcutsPage lists every key the window takes, in a block for each
// group under its name: the action on the left and its keys on the right.
func (a *App) shortcutsPage() {
	for _, group := range shortcutGroups {
		ui.Column().Key(group.name).Style(style.Gap(partHeadGap)).Children(func() {
			a.partHeadRow(group.icon, group.name, func() {})
			a.settingsBlock("keys", func() {
				for _, s := range group.shortcuts {
					ui.Row().Key(s.label).Style(style.MinHeight(settingRowHeight), style.Padding(settingRowPad, 0, settingRowPad, 0), style.Gap(gapLoose*2)).Children(func() {
						ui.Text(s.label).Style(style.FontSize(sizeUI), style.Grow(1), style.MinWidth(0))
						a.keycaps(a.prefs.keys[s.id].caps())
					})
				}
			})
		})
	}
}
