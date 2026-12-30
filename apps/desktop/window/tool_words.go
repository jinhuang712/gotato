package window

import (
	"encoding/json"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolKind is what the window knows of a tool.
type toolKind struct {
	// did and does are the words for what it did and, while it runs, does.
	did, does string
	// mark stands in for these words in the line of a call.
	mark *ui.SVG
	// motion takes the place of the mark while the call is the moving line.
	motion *markMotion
	// onFile says that its target is one file.
	onFile bool
	// source is what the cost of its results counts to.
	source costSource
}

// toolKinds are the tools the window knows, by their IDs. The results of the
// others count to the conversation, as those of a tool with no source here do.
var toolKinds = map[string]toolKind{
	contract.ToolRead:      {did: "Read", does: "Reading", mark: iconToolRead, motion: motionRead, onFile: true, source: costFromFiles},
	contract.ToolWrite:     {did: "Wrote", does: "Writing", mark: iconToolWrite, motion: motionWrite, onFile: true},
	contract.ToolEdit:      {did: "Edited", does: "Editing", mark: iconToolEdit, motion: motionEdit, onFile: true},
	contract.ToolBash:      {did: "Ran", does: "Running", mark: iconToolBash, motion: motionBash, source: costFromCommands},
	contract.ToolView:      {did: "Viewed", does: "Viewing", mark: iconToolView, motion: motionView, onFile: true, source: costFromImages},
	contract.ToolWebSearch: {did: "Searched the web for", does: "Searching the web for", mark: iconToolWeb, motion: motionSearch, source: costFromWeb},
	contract.ToolWebFetch:  {did: "Read", does: "Reading", mark: iconToolPage, motion: motionFetch, source: costFromWeb},
	contract.ToolLoadSkill: {did: "Loaded skill", does: "Loading skill", mark: iconToolSkill, motion: motionSkill},
	contract.ToolRemember:  {did: "Suggested a rule", does: "Suggesting a rule", mark: iconRule, motion: motionRemember},
}

// toolKindOf is the kind of the tool of an ID, and for one the window does not
// know a plug and its name in words. known tells the two apart.
func toolKindOf(id string) (kind toolKind, known bool) {
	if kind, known = toolKinds[id]; known {
		return kind, true
	}
	name := toolName(id)
	return toolKind{did: name, does: name, mark: iconToolOther, motion: motionWorking}, false
}

// toolVerb is the word a tool call's line starts with.
func toolVerb(t *timeline.ToolCall) string {
	kind, _ := toolKindOf(t.ToolID)
	if t.State == timeline.ToolPending || t.State == timeline.ToolRunning {
		return kind.does
	}
	return kind.did
}

// toolMeta is the short fact at the end of a line: how a call that did not
// complete ended, that its result was lost, the lines a change added and
// removed, a command's exit code, how many files it changed, or how long a slow
// call took. A call that went well and fast says nothing, and so does one still
// to end, whose line counts its seconds itself.
func toolMeta(t *timeline.ToolCall) string {
	if t.State == timeline.ToolPending || t.State == timeline.ToolRunning {
		return ""
	}
	if word := endWord(t); word != "" {
		return word
	}
	if added, ok := t.Metadata[contract.MetaAdded]; ok {
		return "+" + added + " −" + t.Metadata[contract.MetaRemoved]
	}
	if code := t.Metadata[contract.MetaExitCode]; code != "" && code != "0" {
		return "exit " + code
	}
	if n := changedCount(t.Metadata); n > 0 {
		return grouped(n) + " changed"
	}
	return seconds(t.Elapsed)
}

// changedCount is how many files a command's result says it changed, and none
// for a result that says nothing the window can read.
func changedCount(meta map[string]string) int {
	var files []contract.ChangedFile
	_ = json.Unmarshal([]byte(meta[contract.MetaChanged]), &files)
	more, _ := strconv.Atoi(meta[contract.MetaChangedMore])
	return len(files) + more
}

// fullCommand is the whole command of a bash call, which its line cuts to
// its first line, or "" for any other call.
func fullCommand(t *timeline.ToolCall) string {
	var args contract.BashArgs
	if t.ToolID != contract.ToolBash || json.Unmarshal(t.Args, &args) != nil {
		return ""
	}
	return args.Command
}

// fullTarget is the whole target of a call: a bash call's command after a
// prompt sign, and the summary of any other.
func fullTarget(t *timeline.ToolCall) string {
	if command := fullCommand(t); command != "" {
		return "$ " + command
	}
	return t.Summary
}
