package postoffice

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// NoticeModelChanged is the kind of the notice that tells a model it took a
// conversation over from another.
const NoticeModelChanged = "model_changed"

// NoticeRunStopped is the kind of the notice that tells a model the Run
// before its own was stopped.
const NoticeRunStopped = "run_stopped"

// NoticeSessionRewound is the kind of the notice that tells a model the
// conversation went back, and that what the tools changed did not.
const NoticeSessionRewound = "session_rewound"

// NoticeSegmentClosed marks a change of files or reports the skills and
// background tasks a compaction took out of sight.
const NoticeSegmentClosed = "segment_closed"

// sessionRewoundText is what a model reads after the conversation went back:
// what happened, and no advice.
// [CONTRACT] the text is public, and the page of notices quotes it.
const sessionRewoundText = "The conversation went back to this point, and what followed it is not shown. Files and other things that tool calls changed after this point were not changed back."

// The kinds of the notices that carry a Session's workspace context and tell a
// model its configuration changed between two Runs: workspace context, a rule
// file, and a skill.
const (
	NoticeWorkspaceContext = contract.NoticeWorkspaceContext
	NoticeRulesChanged     = contract.NoticeRulesChanged
	NoticeRulesActivated   = contract.NoticeRulesActivated
	NoticeSkillChanged     = "skill_changed"
	NoticeMCPChanged       = "mcp_changed"
	NoticeToolDisabled     = "tool_disabled"
	NoticeToolEnabled      = "tool_enabled"
)

// Change is what happened to a rule file or a skill between two Runs.
type Change string

// The changes of a rule file or a skill.
const (
	Added   Change = "added"
	Changed Change = "changed"
	Removed Change = "removed"
)

// runStoppedText is what a model reads of a stopped Run: what happened, and
// no advice.
// [CONTRACT] the text is public and the maintainer chose it; the Records of earlier conversations hold it, and the page of notices quotes it.
const runStoppedText = "The last Run was stopped on request before it finished. A tool call that was running then may have taken effect in part."

// Writer says which unit writes a kind of notice.
type Writer string

// The units that write notices.
const (
	// WriterRuntime is the runtime, whose kinds are reserved.
	WriterRuntime Writer = "runtime"
	// WriterHarness is the harness, through an Office.
	WriterHarness Writer = "harness"
)

// Row is one kind of notice in the table: who writes it and what triggers it.
type Row struct {
	// Kind is the notice's kind, as the Record and the Context name it.
	Kind string
	// Writer is the unit that writes it.
	Writer Writer
	// Event is the kind of Event that triggers the notice. It is empty when a
	// condition with no Event of its own does.
	Event core.EventKind
	// When says which Events of that kind trigger the notice, or the
	// condition that does when Event is empty.
	When string
}

// table lists every kind of notice a model of the harness is sent, the
// runtime's own included, so one place names them all.
var table = []Row{
	{
		Kind: core.NoticeContinue, Writer: WriterRuntime, Event: core.EventKindReplyEnded,
		When: "a reply cut at the output limit before it acted",
	},
	{
		Kind: core.NoticeReplyCutOff, Writer: WriterRuntime, Event: core.EventKindReplyCutOff,
		When: "a reply was cut off after some text, and its stream is not sent again",
	},
	{
		Kind: core.NoticeTimeAway, Writer: WriterRuntime,
		When: "a message starts a Run after 30 minutes idle",
	},
	{
		Kind: NoticeModelChanged, Writer: WriterHarness,
		When: "the model of the Run about to start is not the one that wrote the replies above",
	},
	{
		Kind: NoticeWorkspaceContext, Writer: WriterHarness,
		When: "a Session starts its first Run, its workspace or folder instructions change, or a compaction closes its earlier workspace context",
	},
	{
		Kind: NoticeRulesChanged, Writer: WriterHarness,
		When: "a rule file of the Run about to start was added, changed or removed since the Session's last Run",
	},
	{
		Kind: NoticeRulesActivated, Writer: WriterHarness,
		When: "a file tool reads, writes, edits, or views, or a command changes, a path matching one or more path-scoped rules not yet active in the Context",
	},
	{
		Kind: NoticeSkillChanged, Writer: WriterHarness,
		When: "a new skill was added, or a skill whose text the Context holds was changed or removed since the Session's last Run",
	},
	{
		Kind: NoticeMCPChanged, Writer: WriterHarness,
		When: "an MCP server was added, changed or removed since the Session's last Run",
	},
	{
		Kind: NoticeToolDisabled, Writer: WriterHarness,
		When: "an experimental tool frozen into this Session was disabled between Runs",
	},
	{
		Kind: NoticeToolEnabled, Writer: WriterHarness,
		When: "an experimental tool frozen into this Session was re-enabled between Runs",
	},
	{
		Kind: NoticeRunStopped, Writer: WriterHarness, Event: core.EventKindRunEnded,
		When: "a Run ended as canceled",
	},
	{
		Kind: NoticeSessionRewound, Writer: WriterHarness, Event: core.EventKindSessionRewound,
		When: "the Session went back past a tool call, or was forked from before one",
	},
	{
		Kind: NoticeSegmentClosed, Writer: WriterHarness, Event: core.EventKindSegmentClosed,
		When: "a Segment closed over a changed file or a loaded skill, or while a background task ran",
	},
}

// SegmentClosed signals file changes and names the skills and background
// tasks at the time of closing. The Segment itself carries the file list.
func SegmentClosed(sessionID string, segment int, ledger timeline.Ledger, tasks []contract.TaskInfo) (Letter, bool) {
	var said []string
	if len(ledger.Changed) > 0 || ledger.ChangedMore > 0 {
		said = append(said, "Files changed in it.")
	}
	if skills := ledger.Skills; len(skills) > 0 {
		said = append(said, "Skills loaded in it, whose text is not shown any more: "+strings.Join(skills, ", ")+".")
	}
	if len(tasks) > 0 {
		running := make([]string, len(tasks))
		for i, task := range tasks {
			running[i] = task.ID + " (" + task.Command + "), output in " + task.Log
		}
		said = append(said, "Background tasks that ran when it closed: "+strings.Join(running, "; ")+".")
	}
	if len(said) == 0 {
		return Letter{}, false
	}
	return Letter{SessionID: sessionID, Kind: NoticeSegmentClosed, Text: fmt.Sprintf("Segment %d closed. %s", segment, strings.Join(said, " "))}, true
}

// Table returns every kind of notice, in the order the table lists them.
func Table() []Row {
	return slices.Clone(table)
}

// ModelChanged builds the letter that tells the model of the Run about to
// start that another model wrote the replies above it. wrote is the model
// that wrote them, empty when the Session has no reply yet, and now is the
// model of the Run. It reports false when the two are the same or no model
// wrote a reply, since nothing changed.
func ModelChanged(sessionID, wrote, now string) (Letter, bool) {
	if wrote == "" || wrote == now {
		return Letter{}, false
	}
	text := "The model answering this conversation changed from " + wrote + " to " + now +
		". The replies above were written by " + wrote + ", which was shown the results of its tool calls in full; " +
		"a result may be shown differently now."
	return Letter{SessionID: sessionID, Kind: NoticeModelChanged, Text: text}, true
}

// WorkspaceContext builds the append-only Session context notice carrying the
// workspace binding, rules, folder instructions, and skill catalog.
func WorkspaceContext(sessionID, content string) Letter {
	return Letter{SessionID: sessionID, Kind: NoticeWorkspaceContext, Text: content}
}

// RulesChanged builds the letter that tells the model of the Run about to
// start what happened to the rule file at path since the Session's last Run
// began, carrying the updated rule text when added or changed so the top-level
// system prefix never has to be rewritten.
func RulesChanged(sessionID, path string, change Change, content string) Letter {
	text := "The rules in " + path + " were " + string(change) + " during this conversation. The replies above were given the earlier rules, which said something else."
	switch {
	case change == Removed:
		text += " Those rules no longer apply."
	case content != "":
		text += "\n<instructions path=\"" + path + "\">\n" + content + "\n</instructions>"
	}
	return Letter{SessionID: sessionID, Kind: NoticeRulesChanged, Text: text}
}

// SkillAdded builds the letter that tells the model a new skill became
// available on disk between Runs, without modifying the earlier prefix.
func SkillAdded(sessionID, name, description string) Letter {
	return Letter{SessionID: sessionID, Kind: NoticeSkillChanged,
		Text: "The skill " + name + " is now available: " + description + ". Load it with load_skill if needed."}
}

// SkillChanged builds the letter that tells the model of the Run about to
// start what happened to a skill it loaded.
func SkillChanged(sessionID, name string, change Change) Letter {
	return Letter{SessionID: sessionID, Kind: NoticeSkillChanged,
		Text: "The skill " + name + " was " + string(change) + " after you loaded it, so its text above is out of date."}
}

// SkillChange describes one skill addition, update, or removal for batching.
type SkillChange struct {
	Name        string
	Change      Change
	Description string
	WasLoaded   bool
}

// SkillChangeLetters builds the minimal deterministic skill_changed letters:
// a single change keeps its dedicated wording, while two or more changes batch
// into one letter to stay within the pending notice queue budget.
func SkillChangeLetters(sessionID string, items []SkillChange) []Letter {
	if len(items) == 0 {
		return nil
	}
	if len(items) == 1 {
		return []Letter{singleSkillLetter(sessionID, items[0])}
	}
	var b strings.Builder
	b.WriteString("Multiple skills changed during this conversation:")
	for _, item := range items {
		appendSkillBullet(&b, item)
	}
	return []Letter{{SessionID: sessionID, Kind: NoticeSkillChanged, Text: b.String()}}
}

func singleSkillLetter(sessionID string, item SkillChange) Letter {
	if item.Change == Added && !item.WasLoaded {
		return SkillAdded(sessionID, item.Name, item.Description)
	}
	return SkillChanged(sessionID, item.Name, loadedSkillChange(item.Change))
}

func appendSkillBullet(b *strings.Builder, item SkillChange) {
	if item.Change == Added && !item.WasLoaded {
		fmt.Fprintf(b, "\n- The skill %s is now available: %s. Load it with load_skill if needed.", item.Name, item.Description)
		return
	}
	fmt.Fprintf(b, "\n- The skill %s was %s after you loaded it, so its text above is out of date.", item.Name, loadedSkillChange(item.Change))
}

func loadedSkillChange(ch Change) Change {
	if ch == Added {
		return Changed
	}
	return ch
}

// MCPReach is how a model comes to the tools of an MCP server that was added or
// changed while its conversation goes, in the words the model reads.
type MCPReach string

const (
	// MCPThroughFixedTools is for a conversation that has mcp_search and
	// call_tool.
	MCPThroughFixedTools MCPReach = "Use mcp_search to inspect its tools and schemas, and call_tool to invoke them."
	// MCPAfterCompaction is for a conversation that began with no server, and
	// so has neither: its tools stay as they are until a compaction.
	MCPAfterCompaction MCPReach = "This conversation cannot use its tools until it is compacted; a new conversation can."
)

// MCPChanged builds the letter that tells the model an MCP server was added,
// changed, or removed between Runs without mutating the request's tool list.
func MCPChanged(sessionID, server string, change Change, reach MCPReach) Letter {
	if change == Removed {
		return Letter{SessionID: sessionID, Kind: NoticeMCPChanged,
			Text: "MCP server " + server + " was removed during this conversation; its tools are no longer available."}
	}
	return Letter{SessionID: sessionID, Kind: NoticeMCPChanged,
		Text: "MCP server " + server + " was " + string(change) + " during this conversation. " + string(reach)}
}

// MCPChangeLetters builds the minimal deterministic mcp_changed letters: a
// single server change keeps its dedicated wording, while two or more batch
// into one letter so large MCP changes never exhaust the pending notice queue.
func MCPChangeLetters(sessionID string, diff map[string]Change, reach MCPReach) []Letter {
	if len(diff) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(diff))
	if len(names) == 1 {
		return []Letter{MCPChanged(sessionID, names[0], diff[names[0]], reach)}
	}
	var b strings.Builder
	b.WriteString("Multiple MCP servers changed during this conversation:")
	for _, server := range names {
		if diff[server] == Removed {
			fmt.Fprintf(&b, "\n- MCP server %s was removed; its tools are no longer available.", server)
			continue
		}
		fmt.Fprintf(&b, "\n- MCP server %s was %s. %s", server, diff[server], reach)
	}
	return []Letter{{SessionID: sessionID, Kind: NoticeMCPChanged, Text: b.String()}}
}

// ToolDisabled builds the append-only notice informing the model that an
// experimental tool whose schema stays frozen in the Session was disabled.
func ToolDisabled(sessionID, toolName string) Letter {
	return Letter{
		SessionID: sessionID,
		Kind:      NoticeToolDisabled,
		Text:      "The experimental tool " + toolName + " was disabled during this conversation and is no longer available.",
	}
}

// ToolEnabled builds the append-only notice informing the model that an
// experimental tool previously tombstoned in this Session was re-enabled.
func ToolEnabled(sessionID, toolName string) Letter {
	return Letter{
		SessionID: sessionID,
		Kind:      NoticeToolEnabled,
		Text:      "The experimental tool " + toolName + " was re-enabled during this conversation and is available again.",
	}
}

// RunStopped builds the letter that tells the model of a Session's next Run
// that the Run before it was stopped. It reports false for a Run that ended
// any other way. One stop of a Run is one fact, so the Run's end triggers
// the letter and a request to stop does not: a Run has one however many
// times its stop was asked for.
func RunStopped(ended core.RunEnded) (Letter, bool) {
	if ended.Status != core.RunStatusCanceled {
		return Letter{}, false
	}
	return Letter{SessionID: string(ended.SessionID), Kind: NoticeRunStopped, Text: runStoppedText}, true
}

// SessionRewound builds the letter that tells the model of the Run about to
// start that the conversation went back and the work of its tools did not.
// events are those of the Session that went back, or that this one was forked
// from; kept is the number of the last one it goes on from, and waiting are
// the notices that wait. It reports false when no tool call started after kept
// or straddled kept, since nothing was left changed, and when the same letter
// already waits from an earlier time.
func SessionRewound(sessionID string, kept uint64, waiting []core.PendingNotice, events []core.Event) (Letter, bool) {
	waits := slices.ContainsFunc(waiting, func(n core.PendingNotice) bool { return n.Kind == NoticeSessionRewound })
	if waits || !toolRanAfter(events, kept) {
		return Letter{}, false
	}
	return Letter{SessionID: sessionID, Kind: NoticeSessionRewound, Text: sessionRewoundText}, true
}

func toolRanAfter(events []core.Event, kept uint64) bool {
	openCalls := map[models.ToolCallID]bool{}
	for _, event := range events {
		num := event.Head().Number
		if num > kept {
			if postCutToolActivity(event, openCalls) {
				return true
			}
			continue
		}
		trackOpenTool(event, openCalls)
	}
	return len(openCalls) > 0
}

func trackOpenTool(event core.Event, openCalls map[models.ToolCallID]bool) {
	switch e := event.(type) {
	case core.ToolStarted:
		openCalls[e.CallID] = true
	case core.ToolEnded:
		delete(openCalls, e.CallID)
	case core.ToolResultCommitted:
		if e.Message.ToolResult != nil {
			delete(openCalls, e.Message.ToolResult.CallID)
		}
	}
}

func postCutToolActivity(event core.Event, openCalls map[models.ToolCallID]bool) bool {
	switch e := event.(type) {
	case core.ToolStarted:
		return true
	case core.ToolEnded:
		return openCalls[e.CallID]
	case core.ToolResultCommitted:
		return e.Message.ToolResult != nil && openCalls[e.Message.ToolResult.CallID]
	}
	return false
}
