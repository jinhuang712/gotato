package window

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// verb is the words for what a tool did and, while it runs, does.
type verb struct{ did, does string }

// toolVerbs are the verbs of the tools. A tool with no entry is named by its
// ID.
var toolVerbs = map[string]verb{
	contract.ToolRead:      {"Read", "Reading"},
	contract.ToolWrite:     {"Wrote", "Writing"},
	contract.ToolEdit:      {"Edited", "Editing"},
	contract.ToolBash:      {"Ran", "Running"},
	contract.ToolView:      {"Viewed", "Viewing"},
	contract.ToolWebSearch: {"Searched the web for", "Searching the web for"},
	contract.ToolWebFetch:  {"Read", "Reading"},
	contract.ToolLoadSkill: {"Loaded skill", "Loading skill"},
	contract.ToolRemember:  {"Suggested a rule", "Suggesting a rule"},
}

// toolVerb is the word a tool call's line starts with: for a tool with no
// verb of its own, its name in words.
func toolVerb(t *timeline.ToolCall) string {
	words, ok := toolVerbs[t.ToolID]
	if !ok {
		return toolName(t.ToolID)
	}
	if t.State == timeline.ToolPending || t.State == timeline.ToolRunning {
		return words.does
	}
	return words.did
}

// toolMeta is the short fact at the end of a line: how a call that did not
// complete ended, the lines a change added and removed, a command's exit
// code, how many files it changed, or how long a slow call took. A call that went well and fast says
// nothing, and so does one still to end, whose line counts its seconds
// itself.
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
		return fmt.Sprintf("%d changed", n)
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
