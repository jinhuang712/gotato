package harness

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
)

// recordHolder is the Transcript shape (such as *store.Writer) that exposes
// its live Record to TurnPreparers without importing runtime/store.
type recordHolder interface {
	Record() *record.Record
}

type transcriptFlusher interface {
	Flush(context.Context) error
}

// harnessSegments builds Segments like compaction.CodeSegments while stripping
// the text of rebased workspace and configuration notices so closed Segments
// carry no stale rules or workspace blocks, preserving call group numbering.
type harnessSegments struct{}

var _ compaction.Builder = harnessSegments{}

func (harnessSegments) Build(closed []models.Message, info compaction.SegmentInfo) (core.Segment, error) {
	filtered := make([]models.Message, len(closed))
	for i, m := range closed {
		if m.Role == models.RoleNotice && m.Notice != nil && isRebasedNotice(m.Notice.Kind) {
			m.Parts = nil
		}
		filtered[i] = m
	}
	return compaction.CodeSegments{}.Build(filtered, info)
}

func isRebasedNotice(kind string) bool {
	switch kind {
	case postoffice.NoticeWorkspaceContext, postoffice.NoticeRulesChanged, postoffice.NoticeSkillChanged, postoffice.NoticeMCPChanged:
		return true
	}
	return false
}

// segmentNoticePreparer runs immediately after AutoCompactor in PrepareTurn so
// any Segment closed during this Turn gets its segment_closed notice and a
// mechanically rebased workspace_context notice queued and committed before the
// next model request is built.
type segmentNoticePreparer struct{ h *Harness }

var (
	_ core.TurnPreparer      = segmentNoticePreparer{}
	_ core.AdvisoryExtension = segmentNoticePreparer{}
)

func (segmentNoticePreparer) Advisory() bool { return true }

func (p segmentNoticePreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	holder, ok := pending.Transcript.(recordHolder)
	if !ok || holder == nil {
		return core.TurnPrepared{}, nil
	}
	segments, compacted := closedThisTurn(holder.Record().Events())
	if !compacted {
		return core.TurnPrepared{}, nil
	}
	if err := flushBeforeNotice(ctx, pending); err != nil {
		return core.TurnPrepared{}, err
	}
	id := string(pending.SessionID)
	sent := false
	for _, seg := range segments {
		// [LIMITATION] a letter that cannot be written is lost: the Recap and read_result still lead to the same facts.
		if p.h.sendClosed(ctx, id, seg) == nil {
			sent = true
		}
	}
	if p.h.rebaseWorkspaceContext(ctx, id, holder.Record().Tail()) {
		sent = true
	}
	if p.h.rebaseMCP(ctx, id) {
		sent = true
	}
	return core.TurnPrepared{Changed: sent}, nil
}

func (h *Harness) rebaseWorkspaceContext(ctx context.Context, id string, tail []models.Message) bool {
	if h.cfg.Versions == nil {
		return false
	}
	now := h.cfg.Versions(models.SessionID(id))
	if now.ContextText == "" || lastWorkspaceContext(tail) == now.ContextText {
		return false
	}
	return h.office.Send(ctx, postoffice.WorkspaceContext(id, now.ContextText)) == nil
}

func flushBeforeNotice(ctx context.Context, pending core.PendingTurn) error {
	if pending.Flush != nil {
		if err := pending.Flush(ctx); err != nil {
			return err
		}
	}
	if flusher, ok := pending.Transcript.(transcriptFlusher); ok {
		return flusher.Flush(ctx)
	}
	return nil
}

// closedThisTurn returns any non-merged Segments appended at the tail of
// events by AutoCompactor during this PrepareTurn, in chronological order, and
// whether any Segment (closed or merged) was written.
func closedThisTurn(events []core.Event) (segments []core.Segment, compacted bool) {
	for _, event := range slices.Backward(events) {
		switch e := event.(type) {
		case core.SegmentClosed:
			compacted = true
			if len(e.Segment.Merged) == 0 && e.Segment.Source.FromNumber > 0 {
				segments = append(segments, e.Segment)
			}
		case core.CompactionStarted, core.CompactionEnded, core.CompactionFailed, core.ToolUnloaded, core.ExtensionFailed:
		default:
			slices.Reverse(segments)
			return segments, compacted
		}
	}
	slices.Reverse(segments)
	return segments, compacted
}

// noteClosed keeps a Segment that closed between two Runs for the next Run's
// noteBefore pass. Segments closed inside a Run are delivered synchronously by
// segmentNoticePreparer right before the next model call, so noteClosed does
// not spawn a racy goroutine for them. A merged Segment has no letter.
func (h *Harness) noteClosed(id string, segment core.Segment) {
	if len(segment.Merged) > 0 || segment.Source.FromNumber == 0 {
		return
	}
	h.mu.Lock()
	if h.running[id] == "" {
		if h.closed == nil {
			h.closed = map[string][]core.Segment{}
		}
		h.closed[id] = append(h.closed[id], segment)
	}
	h.mu.Unlock()
}

// takeClosed returns the Segments kept for the Session's next Run, and keeps
// them no longer.
func (h *Harness) takeClosed(id string) []core.Segment {
	h.mu.Lock()
	defer h.mu.Unlock()
	closed := h.closed[id]
	delete(h.closed, id)
	return closed
}

// sendClosed writes the letter of a Segment that closed, when there is something
// to say: the files the tools changed in it, the skills loaded in it and the
// background tasks that run now. The runtime knows none of them.
func (h *Harness) sendClosed(ctx context.Context, id string, segment core.Segment) error {
	events, err := h.runner.Events(ctx, id)
	if err != nil {
		return err
	}
	done := timeline.New()
	for _, event := range events {
		if n := event.Head().Number; n >= segment.Source.FromNumber && n <= segment.Source.ToNumber {
			done.Apply(event)
		}
	}
	h.mu.Lock()
	workspace := ""
	if f := h.sessions[id]; f != nil {
		workspace = f.workspace
	}
	h.mu.Unlock()
	ledger := done.Ledger()
	files := make([]string, len(ledger.Changed))
	for i, file := range ledger.Changed {
		files[i] = within(workspace, file.Path)
		if file.Deleted {
			files[i] += " (deleted)"
		}
	}
	letter, ok := postoffice.SegmentClosed(id, segment.Number, files, ledger.Skills, h.runningTasks(id))
	if !ok {
		return nil
	}
	return h.office.Send(ctx, letter)
}

// runningTasks lists the background tasks of the Session id that run now.
func (h *Harness) runningTasks(id string) []contract.TaskInfo {
	if h.cfg.Tasks == nil {
		return nil
	}
	var out []contract.TaskInfo
	for _, task := range h.cfg.Tasks.Tasks() {
		if task.Running && task.Session == id {
			out = append(out, task)
		}
	}
	return out
}

// within is path as the Agent's tools take it: relative to the Workspace when
// it is in it.
func within(workspace, path string) string {
	rel, err := filepath.Rel(workspace, path)
	if workspace == "" || err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}
