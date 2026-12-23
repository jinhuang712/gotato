package window

import (
	"path/filepath"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
				a.aboutRow(f.key, f.name, func() { a.pathValue(f.path).Style(style.TextColor(a.look.text2)) }, a.opener.openAction("Open", f.path)...)
			}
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
