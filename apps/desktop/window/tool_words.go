package window

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// toolKind is what the window knows of a tool.
type toolKind struct {
	// word leads the line of a call that has no recap, and stays as the call
	// runs and ends. did and does say what it did and, while it runs, does.
	word, did, does string
	// mark stands for the tool in the lists of what a conversation used.
	mark *ui.SVG
	// motion plays beside the line of a call while it is the moving one.
	motion *markMotion
	// onFile says that its target is one file.
	onFile bool
	// source is what the cost of its results counts to.
	source costSource
}

// toolKinds are the tools with their own wording, by ID. The results of the
// others count to the conversation, as those of a tool with no source here do.
var toolKinds = map[string]toolKind{
	contract.ToolRead:      {word: "Read", did: "Read", does: "Reading", mark: iconToolRead, motion: motionRead, onFile: true, source: costFromFiles},
	contract.ToolWrite:     {word: "Write", did: "Wrote", does: "Writing", mark: iconToolWrite, motion: motionWrite, onFile: true},
	contract.ToolEdit:      {word: "Edit", did: "Edited", does: "Editing", mark: iconToolEdit, motion: motionEdit, onFile: true},
	contract.ToolBash:      {word: "Run", did: "Ran", does: "Running", mark: iconToolBash, motion: motionBash, source: costFromCommands},
	contract.ToolView:      {word: "View", did: "Viewed", does: "Viewing", mark: iconToolView, motion: motionView, onFile: true, source: costFromImages},
	contract.ToolWebSearch: {word: "Search", did: "Searched the web for", does: "Searching the web for", mark: iconToolWeb, motion: motionSearch, source: costFromWeb},
	contract.ToolWebFetch:  {word: "Read page", did: "Read", does: "Reading", mark: iconToolPage, motion: motionFetch, source: costFromWeb},
	contract.ToolLoadSkill: {word: "Load skill", did: "Loaded skill", does: "Loading skill", mark: iconToolSkill, motion: motionSkill},
	contract.ToolRemember:  {word: "Suggest a rule", did: "Suggested a rule", does: "Suggesting a rule", mark: iconRule, motion: motionRemember},
}

// toolKindOf reports whether a tool is built in. Tools without special wording
// use their name and share the plug in inspection cards.
func toolKindOf(id string) (kind toolKind, known bool) {
	if kind, known = toolKinds[id]; known {
		return kind, true
	}
	name := toolName(id)
	motion, native := nativeMotions[id]
	if !native {
		motion = motionWorking
	}
	return toolKind{word: name, did: name, does: name, mark: iconToolOther, motion: motion}, native
}

// toolRecap keeps a blank recap from hiding the action and its target.
func toolRecap(t *timeline.ToolCall) string { return strings.TrimSpace(t.Recap()) }

// toolText is the text the line of a tool call draws, in order: the word for the
// tool, the recap and the target, each empty where the line leaves it out.
type toolText struct{ word, recap, target string }

// toolTextOf is the text of the line of t, whose recap is given, at a detail
// level. A recap says what a tool the window knows does, so the word goes, and
// only the default level shows the target beside it.
func toolTextOf(t *timeline.ToolCall, recap, detail string) toolText {
	text := toolText{recap: recap, target: t.Summary}
	if kind, known := toolKindOf(t.ToolID); !known || recap == "" {
		text.word = kind.word
	}
	if recap != "" && detail != detailDefault {
		text.target = ""
	}
	return text
}

// beforeRecap, beforeTarget and drawn are what the find field reads: the text
// before a part, and all of it. The parts stand on lines of their own, since a
// match in two of them could not be marked.
func (x toolText) beforeRecap() string  { return x.word + "\n" }
func (x toolText) beforeTarget() string { return x.beforeRecap() + x.recap + "\n" }
func (x toolText) drawn() string        { return x.beforeTarget() + x.target }

// toolVerb is what a tool call did or does, in a word or two.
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
