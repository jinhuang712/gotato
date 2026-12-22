package window

import (
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// settingsNote is the notice at the end of a conversation whose task began
// before a change of the settings it runs with.
var settingsNote = &timeline.Item{ID: "settings-changed", Kind: timeline.ItemNotice, Text: "Settings changed. They take effect after this task."}

// settingsChanged marks the Runs in flight that go on with the settings from
// before a change: a Run keeps its MCP servers, rules and compaction size
// until it ends. holds reports whether the change concerns a conversation.
func (a *App) settingsChanged(holds func(cv *conversation) bool) {
	for _, cv := range a.convs {
		if run := cv.live.Peek().Run(); run.Running && holds(cv) {
			cv.oldSettings.Set(run.ID)
		}
	}
}

// everyConversation is the reach of a change that concerns all of them.
func everyConversation(*conversation) bool { return true }

// withSettingsNote is rows with settingsNote under them while run goes on with
// the settings from before a change. A binding that calls it follows both.
func (cv *conversation) withSettingsNote(rows []streamRow, run timeline.Run) []streamRow {
	if changed := cv.oldSettings.Get(); !run.Running || changed == "" || changed != run.ID {
		return rows
	}
	return append(rows, streamRow{item: settingsNote})
}

// worksIn reports whether a conversation works in folder, under it, or in a
// named Workspace that has it.
func (a *App) worksIn(cv *conversation, folder string) bool {
	info, _ := a.session(cv.id)
	space, _ := a.spaceByDir(info.Workspace)
	for _, f := range space.Folders {
		if rest, home := strings.CutPrefix(f.Path, "~/"); f.Path == folder || home && filepath.Join(a.cfg.Home, rest) == folder {
			return true
		}
	}
	rel, err := filepath.Rel(folder, info.Workspace)
	return info.Workspace != "" && err == nil && filepath.IsLocal(rel)
}
