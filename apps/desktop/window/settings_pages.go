package window

import (
	"fmt"
	"path/filepath"
	"strings"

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

// daemonPage says how the Daemon stands and where it keeps its files. It is
// made anew as the Daemon's status changes.
func (a *App) daemonPage() {
	ui.Dynamic(func() {
		st := a.status.Get()
		a.group("process", func() {
			a.settingRow("process", "Process ID", func() {
				a.value(fmt.Sprint(st.PID)).Style(style.FontFeatures("tnum"))
			})
			if st.Version != "" {
				a.settingRow("version", "Version", func() { a.value(st.Version).Style(style.FontFeatures("tnum")) })
			}
			a.settingRow("socket", "Socket", func() { a.pathValue(st.Socket) })
			a.settingRow("alive", "Kept alive by", func() { a.value(keptAlive(st.Leases.Clients, st.Leases.Runs, st.Leases.Tasks)) })
		})
		a.group("files", func() {
			sessions, logs := dataPath(st.DataDir, sessionsDir), dataPath(st.DataDir, logsDir)
			a.settingRow("sessions", "Conversations", func() { a.pathValue(sessions) }, a.openAction("Open the conversations folder", sessions)...)
			a.settingRow("logs", "Logs", func() { a.pathValue(logs) }, a.openAction("Open the logs folder", logs)...)
			a.settingRow("config", "Configuration", func() { a.pathValue(a.globalDir()) })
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

// keptAlive says what keeps the Daemon running: the windows open on it, the
// tasks it works on and those in the background.
func keptAlive(windows, working, background int) string {
	var parts []string
	for _, p := range []struct {
		n         int
		one, many string
	}{
		{windows, "window", "windows"},
		{working, "conversation at work", "conversations at work"},
		{background, "background task", "background tasks"},
	} {
		switch {
		case p.n == 1:
			parts = append(parts, "1 "+p.one)
		case p.n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.many))
		}
	}
	if len(parts) == 0 {
		return "Nothing. It stops soon"
	}
	return strings.Join(parts, ", ")
}
