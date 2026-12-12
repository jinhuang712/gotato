package window

import (
	"path/filepath"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The folders the Settings view points at, under the Daemon's data folder.
const (
	// sessionsDir and logsDir are where the Daemon keeps the conversations
	// and its log, in its data folder.
	sessionsDir = "sessions"
	logsDir     = "logs"
)

// globalDir is the configuration folder: what the Daemon says, else the one
// under the home directory. A binding that calls it follows the Daemon's
// status.
func (a *App) globalDir() string {
	if dir := a.status.Get().GlobalDir; dir != "" {
		return dir
	}
	return filepath.Join(a.cfg.Home, ".config", "gotato")
}

// fileActions are the actions of a row that names a file: open it, and
// show it in Finder.
func (a *App) fileActions(path string) []rowAction {
	return append(a.openAction("Open", path), a.revealAction(path)...)
}

// skillRow builds one skill: its name, its description, from, which names
// where it comes from, and path, where the row shows one.
func (a *App) skillRow(sk contract.SkillInfo, from, path string) {
	a.settingRow(sk.Path, sk.Name, a.skillBody(sk, from, path), a.fileActions(sk.Path)...)
}

// spaceSkillRow builds a skillRow of a Workspace's view, which, like a
// folder's row, shows its actions under the pointer alone.
func (a *App) spaceSkillRow(sk contract.SkillInfo, from string) {
	a.settingRowOf(sk.Path, sk.Name, a.skillBody(sk, from, ""), func() { a.hoverActions(sk.Path, a.fileActions(sk.Path)) })
}

// skillBody builds what a skill's row says besides its name: its description
// and, under it, from and path.
func (a *App) skillBody(sk contract.SkillInfo, from, path string) func() {
	return func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			a.value(sk.Description)
			ui.Row().Style(style.Gap(gapLoose)).Children(func() {
				a.label(from).Style(style.NoShrink(true))
				if path != "" {
					a.pathValue(path).Style(style.TextColor(a.look.muted))
				}
			})
		})
	}
}

// aboutPage says which version runs and where the app keeps its files: the
// conversations, the logs and the configuration, each of which opens. It is
// made anew as the Daemon's status changes.
func (a *App) aboutPage() {
	ui.Dynamic(func() {
		st := a.status.Get()
		a.settingsBlock("about", func() {
			if st.Version != "" {
				a.aboutRow("version", "Version", func() {
					ui.Text(st.Version).Selectable().Style(style.FontSize(sizeUI), style.TextColor(a.look.text2), style.FontFeatures("tnum"), style.SingleLine(true))
				})
			}
			sessions, logs := dataPath(st.DataDir, sessionsDir), dataPath(st.DataDir, logsDir)
			for _, f := range []struct{ key, name, path string }{
				{"sessions", "Conversations", sessions}, {"logs", "Logs", logs}, {"config", "Configuration", a.globalDir()},
			} {
				a.aboutRow(f.key, f.name, func() { a.pathValue(f.path).Style(style.TextColor(a.look.text2)) }, a.openAction("Open", f.path)...)
			}
		})
	})
}

// aboutRow builds a row of About: its name, its value on one line, and its
// actions, each centered on the row, so a row with a button and one without
// hold their text at one height.
func (a *App) aboutRow(key, name string, value func(), actions ...rowAction) {
	ui.Row().Key(key).Group().Style(style.MinHeight(settingRowHeight), style.Gap(gapLoose*2), style.Align(style.Center)).Children(func() {
		ui.Text(name).Style(style.FontSize(sizeUI), style.Width(settingRowName), style.NoShrink(true), style.SingleLine(true))
		ui.Row().Style(style.Grow(1), style.MinWidth(0)).Children(value)
		a.rowActions(key, a.look.muted, actions)
	})
}

// dataPath is a folder under dir, the Daemon's data folder, or "" while the
// Daemon has not said where that is.
func dataPath(dir, name string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}
