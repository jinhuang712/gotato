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
	a.settingRow(sk.Path, sk.Name, func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			a.value(sk.Description)
			ui.Row().Style(style.Gap(gapLoose)).Children(func() {
				a.label(from).Style(style.NoShrink(true))
				if path != "" {
					a.pathValue(path).Style(style.TextColor(a.look.muted))
				}
			})
		})
	}, a.fileActions(sk.Path)...)
}

// aboutPage says which version runs and where the app keeps its files: the
// conversations, the logs and the configuration, each of which opens. It is
// made anew as the Daemon's status changes.
func (a *App) aboutPage() {
	ui.Dynamic(func() {
		st := a.status.Get()
		a.group("about", func() {
			if st.Version != "" {
				a.settingRow("version", "Version", func() { a.value(st.Version).Style(style.FontFeatures("tnum")) })
			}
			sessions, logs := dataPath(st.DataDir, sessionsDir), dataPath(st.DataDir, logsDir)
			a.settingRow("sessions", "Conversations", func() { a.pathValue(sessions) }, a.openAction("Open", sessions)...)
			a.settingRow("logs", "Logs", func() { a.pathValue(logs) }, a.openAction("Open", logs)...)
			a.settingRow("config", "Configuration", func() { a.pathValue(a.globalDir()) }, a.openAction("Open", a.globalDir())...)
		})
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
