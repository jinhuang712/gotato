package window

import (
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// settingsNote is the notice at the end of a conversation whose task began
// before a change of the settings it runs with.
var settingsNote = &timeline.Item{ID: "settings-changed", Kind: timeline.ItemNotice, Text: "Settings changed. They take effect after this task."}

// settingsChanged marks the Runs in flight that go on with the settings from
// before a change: a Run keeps its MCP servers, rules and compaction size
// until it ends. holds reports whether the change concerns a conversation.
func (c *conversations) settingsChanged(holds func(cv *conversation) bool) {
	for _, cv := range c.byID {
		if run := cv.live.Peek().Run(); run.Running && holds(cv) {
			cv.oldSettings.Set(run.ID)
		}
	}
}

// givenRulesOf reports whether a conversation is given the rules of folder: it
// works in that very folder, or in a named Workspace that binds it. A folder
// under another is not given the rules of the one over it.
func (a *App) givenRulesOf(cv *conversation, folder string) bool {
	info, _ := a.convs.session(cv.id)
	if info.Workspace == "" || folder == "" {
		return false
	}
	space, _ := a.spaces.byDir(info.Workspace)
	return info.Workspace == folder || slices.ContainsFunc(space.Folders, func(f contract.WorkspaceFolder) bool { return a.spaces.expand(f.Path) == folder })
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
