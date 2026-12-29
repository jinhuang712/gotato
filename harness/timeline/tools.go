package timeline

import (
	"cmp"
	"maps"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// toolBook follows the tool calls the model made.
type toolBook struct {
	// items holds the Item of each call.
	items map[models.ToolCallID]*Item
	// reports holds the arguments of the update_session calls that have no
	// result yet.
	reports map[models.ToolCallID][]byte
	running map[models.ToolCallID]bool
	// unended holds the calls that have neither ended nor got a result.
	unended map[models.ToolCallID]bool
}

func newToolBook() toolBook {
	return toolBook{
		items:   map[models.ToolCallID]*Item{},
		reports: map[models.ToolCallID][]byte{},
		running: map[models.ToolCallID]bool{},
		unended: map[models.ToolCallID]bool{},
	}
}

// toolCalled makes the pending Item of one call a reply asked for, right before
// next, or at the end when next is nil. A call of update_session makes none: its
// report waits for the tool to accept it.
func (s *State) toolCalled(c models.ToolCall, at time.Time, next *Item) {
	if c.ToolID == contract.ToolUpdateSession {
		// [DATA-LOSS] a reused ID must not apply the report to an earlier tool call.
		delete(s.tools.items, c.ID)
		s.tools.reports[c.ID] = c.Arguments
		return
	}
	item := &Item{Kind: ItemTool, At: at, Tool: &ToolCall{
		CallID:  c.ID,
		ToolID:  c.ToolID,
		Args:    c.Arguments,
		Summary: handedAs(s.items, summary(c.ToolID, c.Arguments)),
		State:   ToolPending,
	}}
	if skill, ok := contract.SkillOf(c.ToolID); ok {
		item.Tool.ToolID, item.Tool.Summary = contract.ToolLoadSkill, skill
	}
	s.insertBefore(item, "tool:"+string(c.ID), next)
	s.rules.byModel(item)
	// [DATA-LOSS] a reused ID must not confirm an earlier report.
	delete(s.tools.reports, c.ID)
	s.tools.items[c.ID] = item
	s.tools.unended[c.ID] = true
}

func (s *State) toolResultCommitted(e core.ToolResultCommitted) {
	s.turns.noteResult(e, s.run.ID, s.tools.items[e.CallID])
	s.tools.settle(e.CallID)
	if args, ok := s.tools.reports[e.CallID]; ok {
		delete(s.tools.reports, e.CallID)
		// [CONTRACT] a report shows only once update_session accepted it.
		if e.Status == models.ToolResultStatusOK {
			s.reported(updateOf(args), e.Time)
		}
		return
	}
	item := s.tools.items[e.CallID]
	if item == nil {
		return
	}
	item.takeResult(e)
	// [CONTRACT] a successful write can change a file even when its result is lost.
	if e.Status == models.ToolResultStatusOK || item.Tool.Interrupted && item.Tool.State == ToolOK {
		s.files.note(item.Tool)
	}
}

// takeResult puts the result of its call on a tool Item.
func (item *Item) takeResult(e core.ToolResultCommitted) {
	result := e.Message.ToolResult
	if result == nil {
		result = &models.ToolResult{Status: e.Status}
	}
	item.Text, item.Tool.Whole = ResultText(e.Message)
	item.Tool.Metadata = maps.Clone(result.Metadata)
	lost := result.Code == contract.CauseInterrupted && result.Executed
	// [DATA-LOSS] keep the recorded success and never show the recovery message as tool output.
	if lost && item.Tool.State == ToolOK {
		item.Text, item.Tool.Interrupted = "", true
	}
	if item.Tool.State == ToolPending || item.Tool.State == ToolRunning || item.Tool.endedByRun {
		item.Tool.State = stateOf(e.Status)
		item.Tool.endedByRun = false
		item.Tool.Interrupted = lost
	}
}

// runEnded ends the calls that have neither ended nor got a result when
// their Run ends: no call of a Run that ended is still running. A result stored
// after the Run's end still says how its call ended.
func (b *toolBook) runEnded(status core.RunStatus) {
	clear(b.running)
	state := ToolFailed
	if status == core.RunStatusCanceled {
		state = ToolCanceled
	}
	for id := range b.unended {
		if item := b.items[id]; item != nil {
			item.Tool.State, item.Tool.endedByRun = state, true
		}
	}
	clear(b.unended)
}

func (b *toolBook) started(e core.ToolStarted) {
	b.running[e.CallID] = true
	if item := b.items[e.CallID]; item != nil {
		item.Tool.State, item.Tool.Started = ToolRunning, e.Time
	}
}

func (b *toolBook) progress(e core.ToolProgress) {
	if item := b.items[e.CallID]; item != nil {
		item.Tool.Output = tail(item.Tool.Output+e.Text, MaxOutputBytes)
	}
}

func (b *toolBook) ended(e core.ToolEnded) {
	b.settle(e.CallID)
	if item := b.items[e.CallID]; item != nil {
		item.Tool.State, item.Tool.Elapsed = stateOf(e.Status), elapsedMS(e.ElapsedMS)
	}
}

// settle notes that a call has ended or got its result.
func (b *toolBook) settle(id models.ToolCallID) {
	delete(b.running, id)
	delete(b.unended, id)
}

func (b *toolBook) waitingSubagents() bool {
	for id := range b.running {
		if item := b.items[id]; item != nil && item.Tool != nil && item.Tool.ToolID == contract.ToolSpawn {
			return true
		}
	}
	return false
}

func stateOf(status models.ToolResultStatus) ToolState {
	switch status {
	case models.ToolResultStatusOK:
		return ToolOK
	case models.ToolResultStatusBlocked:
		return ToolBlocked
	case models.ToolResultStatusCanceled:
		return ToolCanceled
	}
	return ToolFailed
}

// ResultText is what a tool returned, or the public text of its failure when it
// returned none. Of a result that is too long to keep it is the start, and whole
// is how many bytes the result has in full, which is 0 for one that is here.
func ResultText(m models.Message) (text string, whole int) {
	text = models.TextOf(m)
	result := m.ToolResult
	if result == nil {
		return text, 0
	}
	if cut := result.Spilled; cut != nil {
		return text[:max(0, len(text)-cut.NoteBytes)], cut.Bytes
	}
	return cmp.Or(text, result.SafeError), 0
}

// tail returns the last limit bytes of text, cut at a character boundary.
func tail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	text = text[len(text)-limit:]
	for text != "" && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return text
}
