package timeline

import (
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

// toolCalled makes the pending Item of one call a reply asked for. A call of
// update_session makes none: its report waits for the tool to accept it.
func (s *State) toolCalled(c models.ToolCall, at time.Time) {
	if c.ToolID == contract.ToolUpdateSession {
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
	s.add(item, "tool:"+string(c.ID))
	s.rules.byModel(item)
	s.tools.items[c.ID] = item
	s.tools.unended[c.ID] = true
}

func (s *State) toolResultCommitted(e core.ToolResultCommitted) bool {
	s.turns.noteResult(e, s.run.ID, s.tools.items[e.CallID])
	s.tools.settle(e.CallID)
	if args, ok := s.tools.reports[e.CallID]; ok {
		delete(s.tools.reports, e.CallID)
		// [CONTRACT] a report shows only once update_session accepted it.
		if e.Status == models.ToolResultStatusOK {
			s.reported(updateOf(args), e.Time)
			return true
		}
		return false
	}
	item := s.tools.items[e.CallID]
	if item == nil {
		return false
	}
	item.takeResult(e)
	if e.Status == models.ToolResultStatusOK {
		s.files.note(item.Tool)
	}
	return true
}

// takeResult puts the result of its call on a tool Item.
func (item *Item) takeResult(e core.ToolResultCommitted) {
	result := e.Message.ToolResult
	if result == nil {
		result = &models.ToolResult{Status: e.Status}
	}
	item.Text = resultText(e.Message)
	item.Tool.Metadata = maps.Clone(result.Metadata)
	if item.Tool.State == ToolPending || item.Tool.State == ToolRunning || item.Tool.endedByRun {
		item.Tool.State = stateOf(e.Status)
		item.Tool.endedByRun = false
		item.Tool.Interrupted = result.Code == contract.CauseInterrupted && result.Executed
	}
}

// runEnded ends the calls that have neither ended nor got a result when
// their Run ends: no call of a Run that ended is still running. A call that
// was running when its Run ended as interrupted is marked so: a Session settled
// by an earlier version holds no result for it. A result stored after the Run's
// end still says how its call ended.
func (b *toolBook) runEnded(status core.RunStatus, cause models.ErrorCode) {
	clear(b.running)
	state := ToolFailed
	if status == core.RunStatusCanceled {
		state = ToolCanceled
	}
	for id := range b.unended {
		if item := b.items[id]; item != nil {
			item.Tool.Interrupted = cause == contract.CauseInterrupted && item.Tool.State == ToolRunning
			item.Tool.State, item.Tool.endedByRun = state, true
		}
	}
	clear(b.unended)
}

func (b *toolBook) started(e core.ToolStarted) bool {
	b.running[e.CallID] = true
	item := b.items[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.State = ToolRunning
	item.Tool.Started = e.Time
	return true
}

func (b *toolBook) progress(e core.ToolProgress) bool {
	item := b.items[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.Output = tail(item.Tool.Output+e.Text, MaxOutputBytes)
	return true
}

func (b *toolBook) ended(e core.ToolEnded) bool {
	b.settle(e.CallID)
	item := b.items[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.State = stateOf(e.Status)
	item.Tool.Elapsed = elapsedMS(e.ElapsedMS)
	return true
}

// settle notes that a call has ended or got its result.
func (b *toolBook) settle(id models.ToolCallID) {
	delete(b.running, id)
	delete(b.unended, id)
}

func (b *toolBook) spilled(e core.ToolResultSpilled) bool {
	item := b.items[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.Spilled = true
	return true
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

// resultText returns the text parts of a result, or its public failure text
// when it has none.
func resultText(m models.Message) string {
	if len(m.Parts) == 0 && m.ToolResult != nil {
		m.Parts = m.ToolResult.Content
	}
	text := models.TextOf(m)
	if text == "" && m.ToolResult != nil {
		return m.ToolResult.SafeError
	}
	return text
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
