package window

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The files and folders the Settings view points at, under the Daemon's
// folders.
const (
	// keyFileName is the key file in the configuration folder.
	keyFileName = "env"
	// sessionsDir and logsDir are where the Daemon keeps the conversations
	// and its log, in its data folder.
	sessionsDir = "sessions"
	logsDir     = "logs"
)

// globalDir is the configuration folder: what the Daemon says, else the one
// under the home directory.
func (a *App) globalDir() string {
	if a.status.GlobalDir != "" {
		return a.status.GlobalDir
	}
	return filepath.Join(a.cfg.Home, ".config", "gotato")
}

// keyFile is the file the API key is set in.
func (a *App) keyFile() string { return filepath.Join(a.globalDir(), keyFileName) }

// modelsPage says how the models are reached and which ones answer.
func (a *App) modelsPage(c *ui.Context) {
	a.group(c, "reach", func() {
		key := "Set"
		if !a.catalog.KeySet {
			key = "Not set. Add ANTHROPIC_API_KEY=... to " + a.short(a.keyFile())
		}
		a.settingRow(c, "key", "API key", func() { a.value(c, key) }, a.openAction("Open the key file", a.keyFile())...)
		if a.catalog.Endpoint != "" {
			a.settingRow(c, "endpoint", "Endpoint", func() { a.pathValue(c, a.catalog.Endpoint) })
		}
	})
	if len(a.catalog.Models) == 0 {
		return
	}
	a.group(c, "models", func() {
		a.settingRow(c, "default", "Default", func() {
			a.value(c, a.modelName(a.catalog.DefaultModel)+", "+strings.ToLower(effortName(a.catalog.DefaultEffort))+" effort")
		})
		names := make([]string, len(a.catalog.Models))
		for i, m := range a.catalog.Models {
			names[i] = a.modelName(m.ID)
		}
		a.settingRow(c, "list", "Models", func() { a.value(c, strings.Join(names, ", ")) })
	})
}

// rulesPage lists the rule files every request of this folder carries, and
// what is wrong with them.
func (a *App) rulesPage(c *ui.Context) {
	a.group(c, "folder", func() {
		a.settingRow(c, "folder", "Folder", func() { a.pathValue(c, a.catalog.Workspace) })
	})
	a.group(c, "rules", func() {
		if len(a.catalog.Rules) == 0 {
			a.settingRow(c, "none", "Rules", func() {
				a.value(c, "None. Add AGENTS.md to the folder, or to "+a.short(a.globalDir())+" for every folder")
			})
		}
		for _, r := range a.catalog.Rules {
			a.settingRow(c, r.Path, title(r.Layer), func() {
				a.pathValue(c, r.Path)
				ui.Text(c, bytesOf(r.Bytes)).FontSize(sizeCaption).TextColor(a.look.muted).FontFeatures("tnum").SingleLine().Shrink(0)
			}, a.fileActions(r.Path)...)
		}
	})
	if len(a.catalog.Problems) == 0 {
		return
	}
	a.group(c, "problems", func() {
		for i, p := range a.catalog.Problems {
			a.settingRow(c, fmt.Sprint("problem", i), "Problem", func() { a.value(c, p).TextColor(a.look.bad) })
		}
	})
}

// fileActions are the actions of a row that names a file: open it, and
// show it in Finder.
func (a *App) fileActions(path string) []rowAction {
	return append(a.openAction("Open", path), a.revealAction(path)...)
}

// skillsPage lists the skills the model can load in this folder.
func (a *App) skillsPage(c *ui.Context) {
	a.group(c, "skills", func() {
		if len(a.catalog.Skills) == 0 {
			a.settingRow(c, "none", "Skills", func() {
				a.value(c, "None. Add <name>/SKILL.md under .gotato/skills in the folder, or under "+a.short(filepath.Join(a.globalDir(), "skills")))
			})
		}
		for _, s := range a.catalog.Skills {
			a.settingRow(c, s.Path, s.Name, func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					a.value(c, s.Description)
					ui.Row(c).Gap(gapLoose).Children(func() {
						a.label(c, title(s.Layer)).Shrink(0)
						a.pathValue(c, s.Path).TextColor(a.look.muted)
					})
				})
			}, a.fileActions(s.Path)...)
		}
	})
}

// daemonPage says how the Daemon stands and where it keeps its files.
func (a *App) daemonPage(c *ui.Context) {
	st := a.status
	a.group(c, "process", func() {
		a.settingRow(c, "process", "Process ID", func() {
			a.value(c, fmt.Sprint(st.PID)).FontFeatures("tnum")
		})
		if st.Version != "" {
			a.settingRow(c, "version", "Version", func() { a.value(c, st.Version).FontFeatures("tnum") })
		}
		a.settingRow(c, "socket", "Socket", func() { a.pathValue(c, st.Socket) })
		a.settingRow(c, "alive", "Kept alive by", func() { a.value(c, keptAlive(st.Leases.Clients, st.Leases.Runs, st.Leases.Tasks)) })
	})
	a.group(c, "files", func() {
		sessions, logs := a.dataPath(sessionsDir), a.dataPath(logsDir)
		a.settingRow(c, "sessions", "Conversations", func() { a.pathValue(c, sessions) }, a.openAction("Open the conversations folder", sessions)...)
		a.settingRow(c, "logs", "Logs", func() { a.pathValue(c, logs) }, a.openAction("Open the logs folder", logs)...)
		a.settingRow(c, "config", "Configuration", func() { a.pathValue(c, a.globalDir()) })
	})
}

// dataPath is a folder under the Daemon's data folder, or "" while the
// Daemon has not said where that is.
func (a *App) dataPath(name string) string {
	if a.status.DataDir == "" {
		return ""
	}
	return filepath.Join(a.status.DataDir, name)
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
