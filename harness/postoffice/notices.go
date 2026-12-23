package postoffice

import (
	"fmt"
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
	NoticeWorkspaceContext = contract.LetterWorkspaceContext
	NoticeRulesChanged     = contract.LetterRulesChanged
	NoticeRulesActivated   = contract.LetterRulesActivated
	NoticeSkillChanged     = "skill_changed"
)

// ChangeKind is what happened to a rule or a skill between two Runs, as a notice
// words it.
type ChangeKind string

// The kinds of a change.
const (
	ChangeAdded   ChangeKind = "added"
	ChangeEdited  ChangeKind = "changed"
	ChangeRemoved ChangeKind = "removed"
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
		Kind: NoticeToolsOffered, Writer: WriterHarness,
		When: "the tools the model runs with call are not the ones the Context tells it of: at the first Turn, after a compaction, and when a tool came, went or changed",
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

// SkillChange is one change of the skills a model knows of: a skill that became
// available, or a change of one whose text the model holds.
type SkillChange struct {
	Name string
	Kind ChangeKind
	// Description is that of a skill that was added.
	Description string
}

// SkillsChanged builds the letter that tells the model of the Run about to start
// what happened to its skills. It holds any number of changes, so the runtime's
// queue of notices never overflows, and reports false when nothing changed.
func SkillsChanged(sessionID string, changes []SkillChange) (Letter, bool) {
	if len(changes) == 0 {
		return Letter{}, false
	}
	text := skillSentence(changes[0])
	if len(changes) > 1 {
		text = "Multiple skills changed during this conversation:"
		for _, change := range changes {
			text += "\n- " + skillSentence(change)
		}
	}
	return Letter{SessionID: sessionID, Kind: NoticeSkillChanged, Text: text}, true
}

func skillSentence(c SkillChange) string {
	name := contract.OneLine(c.Name)
	if c.Kind != ChangeAdded {
		return "The skill " + name + " was " + string(c.Kind) + " after you loaded it, so its text above is out of date."
	}
	return "The skill " + name + " is now available: " + ended(contract.OneLine(c.Description)) +
		" Load it before you follow it, with call and no arguments, as " + contract.SkillTool(name) + "."
}

// ended is text with a full stop, unless it ends a sentence already.
func ended(text string) string {
	text = strings.TrimSpace(text)
	if text != "" && strings.ContainsAny(text[len(text)-1:], ".!?") {
		return text
	}
	return text + "."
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
