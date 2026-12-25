package postoffice

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
)

// The kinds of the letters: the notices the harness writes, in the order of the
// table.
const (
	// LetterModelChanged tells a model it took a conversation over from another.
	LetterModelChanged = "model_changed"
	// LetterWorkspaceContext carries the rules, the folders and the skills of a
	// Session's workspace.
	LetterWorkspaceContext = contract.LetterWorkspaceContext
	// LetterRulesChanged tells a model that a rule file changed between two Runs.
	LetterRulesChanged = contract.LetterRulesChanged
	// LetterRulesActivated carries the rules of the files a tool touched.
	LetterRulesActivated = contract.LetterRulesActivated
	// LetterSkillChanged tells a model that a skill changed between two Runs.
	LetterSkillChanged = "skill_changed"
	// LetterToolsOffered tells a model which tools it runs with call, by their
	// definitions. It is appended to the conversation, so a tool that comes, goes
	// or changes leaves the request before it as it was.
	LetterToolsOffered = contract.LetterToolsOffered
	// LetterRunStopped tells a model the Run before its own was stopped.
	LetterRunStopped = "run_stopped"
	// LetterSessionRewound tells a model the conversation went back, and that
	// what the tools changed did not.
	LetterSessionRewound = "session_rewound"
	// LetterSegmentClosed marks a change of files or reports the skills and
	// background tasks a compaction took out of sight.
	LetterSegmentClosed = "segment_closed"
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

	// ofOneRun says that the notice is written for one Run and says nothing true
	// once the Session goes on from before it: it is written anew for the Run that
	// comes instead.
	ofOneRun bool
	// rebased says that the notice is written anew once a compaction closes over
	// it, so the Segment keeps no old text of it.
	rebased bool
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
		Kind: LetterModelChanged, Writer: WriterHarness,
		When:     "the model of the Run about to start is not the one that wrote the replies above",
		ofOneRun: true,
	},
	{
		Kind: LetterWorkspaceContext, Writer: WriterHarness,
		When:     "a Session starts its first Run, its workspace or folder instructions change, or a compaction closes its earlier workspace context",
		ofOneRun: true, rebased: true,
	},
	{
		Kind: LetterRulesChanged, Writer: WriterHarness,
		When:     "a rule file of the Run about to start was added, changed or removed since the Session's last Run",
		ofOneRun: true, rebased: true,
	},
	{
		Kind: LetterRulesActivated, Writer: WriterHarness,
		When:     "a file tool reads, writes, edits, or views, or a command changes, a path matching one or more path-scoped rules not yet active in the Context",
		ofOneRun: true, rebased: true,
	},
	{
		Kind: LetterSkillChanged, Writer: WriterHarness,
		When:     "a new skill was added, or a skill whose text the Context holds was changed or removed since the Session's last Run",
		ofOneRun: true, rebased: true,
	},
	{
		Kind: LetterToolsOffered, Writer: WriterHarness,
		When:    "the tools the model runs with call are not the ones the Context tells it of: at the first Turn, after a compaction, and when a tool came, went or changed",
		rebased: true,
	},
	{
		Kind: LetterRunStopped, Writer: WriterHarness, Event: core.EventKindRunEnded,
		When: "a Run ended as canceled",
	},
	{
		Kind: LetterSessionRewound, Writer: WriterHarness, Event: core.EventKindSessionRewound,
		When: "the Session went back past a tool call, or was forked from before one",
	},
	{
		Kind: LetterSegmentClosed, Writer: WriterHarness, Event: core.EventKindSegmentClosed,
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
	text := fmt.Sprintf("Segment %d closed. %s", segment, strings.Join(said, " "))
	return Letter{SessionID: sessionID, Kind: LetterSegmentClosed, Text: wording.Tell(wording.Fact{Segment: segment}, text)}, true
}

// TellsOfSegment reports whether a notice is the letter of the Segment.
func TellsOfSegment(notice models.Message, number int) bool {
	for fact := range wording.Facts(notice) {
		if fact.Segment == number {
			return true
		}
	}
	return false
}

// isLetter reports whether message is a notice of the kind.
func isLetter(message models.Message, kind string) bool {
	return message.Notice != nil && message.Notice.Kind == kind
}

// Table returns every kind of notice, in the order the table lists them.
//
// [EXTENSION] a test holds the page of notices to it, and a program can list what a model may be sent.
func Table() []Row {
	return slices.Clone(table)
}

// OfOneRun lists the kinds of notice that a Session which goes on from an earlier
// point leaves out, since each is written anew for its next Run.
func OfOneRun() []string {
	var kinds []string
	for _, row := range table {
		if row.ofOneRun {
			kinds = append(kinds, row.Kind)
		}
	}
	return kinds
}

// IsRebased reports whether a notice of the kind is written anew once a
// compaction closes over it.
func IsRebased(kind string) bool {
	return slices.ContainsFunc(table, func(row Row) bool { return row.rebased && row.Kind == kind })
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
	return Letter{SessionID: sessionID, Kind: LetterModelChanged, Text: wording.Plain(text)}, true
}

// WorkspaceContext builds the append-only Session context notice carrying the
// workspace binding, rules, folder instructions, and skill catalog.
func WorkspaceContext(sessionID string, whole wording.Text) Letter {
	return Letter{SessionID: sessionID, Kind: LetterWorkspaceContext, Text: whole}
}

// WorkspaceUpdate builds the notice that gives parts of the workspace context
// anew, and not the whole.
func WorkspaceUpdate(sessionID string, parts ...wording.Text) Letter {
	// [CONTRACT] an update says that it is one, so nothing takes it for a whole workspace context.
	text := wording.Join("\n", wording.Tell(wording.Fact{Update: true}, "<workspace_delta>"), wording.Join("\n\n", parts...), wording.Plain("</workspace_delta>"))
	return Letter{SessionID: sessionID, Kind: LetterWorkspaceContext, Text: text}
}

// WholeWorkspaceContext reports whether message is a notice that gives all of
// the workspace context, which names the place of the Session.
func WholeWorkspaceContext(message models.Message) bool {
	placed := false
	for fact := range wording.Facts(message) {
		if fact.Update {
			return false
		}
		placed = placed || fact.Place != nil
	}
	return placed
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
	return Letter{SessionID: sessionID, Kind: LetterSkillChanged, Text: wording.Plain(text)}, true
}

func skillSentence(c SkillChange) string {
	name := wording.OneLine(c.Name)
	if c.Kind != ChangeAdded {
		return "The skill " + name + " was " + string(c.Kind) + " after you loaded it, so its text above is out of date."
	}
	return "The skill " + name + " is now available: " + ended(wording.OneLine(c.Description)) +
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

// runStoppedText is what a model reads of a stopped Run: what happened, and
// no advice.
// [CONTRACT] the text is public and the maintainer chose it; the Records of earlier conversations hold it, and the page of notices quotes it.
const runStoppedText = "The last Run was stopped on request before it finished. A tool call that was running then may have taken effect in part."

// RunStopped builds the letter that tells the model of a Session's next Run
// that the Run before it was stopped. It reports false for a Run that ended
// any other way. One stop of a Run is one fact, so the Run's end triggers
// the letter and a request to stop does not: a Run has one however many
// times its stop was asked for.
func RunStopped(ended core.RunEnded) (Letter, bool) {
	if ended.Status != core.RunStatusCanceled {
		return Letter{}, false
	}
	return Letter{SessionID: string(ended.SessionID), Kind: LetterRunStopped, Text: wording.Plain(runStoppedText)}, true
}

// sessionRewoundText is what a model reads after the conversation went back:
// what happened, and no advice.
// [CONTRACT] the text is public, and the page of notices quotes it.
const sessionRewoundText = "The conversation went back to this point, and what followed it is not shown. " +
	"Files and other things that tool calls changed after this point were not changed back."

// SessionRewound builds the letter that tells the model of the Run about to
// start that the conversation went back and the work of its tools did not.
// events are those of the Session that went back, or that this one was forked
// from; kept is the number of the last one it goes on from, and waiting are
// the notices that wait. It reports false when no tool call started after kept
// or straddled kept, since nothing was left changed, and when the same letter
// already waits from an earlier time.
func SessionRewound(sessionID string, kept uint64, waiting []core.PendingNotice, events []core.Event) (Letter, bool) {
	waits := slices.ContainsFunc(waiting, func(n core.PendingNotice) bool { return isLetter(n.Message, LetterSessionRewound) })
	if waits || !toolRanAfter(events, kept) {
		return Letter{}, false
	}
	return Letter{SessionID: sessionID, Kind: LetterSessionRewound, Text: wording.Plain(sessionRewoundText)}, true
}

// toolRanAfter reports whether a tool ran after the Event kept: a call that
// started after it, or one that had not ended at it.
func toolRanAfter(events []core.Event, kept uint64) bool {
	open := map[models.ToolCallID]bool{}
	for _, event := range events {
		_, started := event.(core.ToolStarted)
		switch after := event.Head().Number > kept; {
		case after && started:
			return true
		case !after:
			trackOpenTool(event, open)
		}
	}
	return len(open) > 0
}

func trackOpenTool(event core.Event, open map[models.ToolCallID]bool) {
	switch e := event.(type) {
	case core.ToolStarted:
		open[e.CallID] = true
	case core.ToolEnded:
		delete(open, e.CallID)
	case core.ToolResultCommitted:
		if e.Message.ToolResult != nil {
			delete(open, e.Message.ToolResult.CallID)
		}
	}
}
