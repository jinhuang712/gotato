package harness

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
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
	changed, more := timeline.Changes(closed)
	var workspace string
	if len(changed) > 0 && info.Get != nil {
		workspace, _ = info.Get(contract.SessionWorkspace)
	}
	facts := changedFiles(info.Number, workspace, changed, more)
	return compaction.CodeSegments{}.BuildWithFacts(filtered, info, facts)
}

// changedFiles describes the effects of this stretch of history. It never
// consults the current filesystem or a Session's live activity.
func changedFiles(number int, workspace string, changed []timeline.FileChange, more int) string {
	if len(changed) == 0 && more == 0 {
		return ""
	}
	const mostFiles = 40
	files := []string{fmt.Sprintf("Files changed in segment %d:", number)}
	for _, f := range changed[:min(len(changed), mostFiles)] {
		path := within(workspace, f.Path)
		// [CONTRACT] one path cannot introduce another line or a deletion marker.
		if strings.ContainsAny(path, ",<>\"") || strings.HasSuffix(path, " (deleted)") || strings.IndexFunc(path, nonPrinting) >= 0 {
			path = strconv.Quote(path)
		}
		if f.Deleted {
			path += " (deleted)"
		}
		files = append(files, "- "+path)
	}
	if n := len(changed) - mostFiles; n > 0 {
		files = append(files, fmt.Sprintf("and %d more", n))
	}
	if more > 0 {
		files = append(files, "additional paths unlisted by the command")
	}
	return strings.Join(files, "\n")
}

func nonPrinting(r rune) bool { return !strconv.IsPrint(r) }

func isRebasedNotice(kind string) bool {
	switch kind {
	case postoffice.NoticeWorkspaceContext, postoffice.NoticeRulesChanged, postoffice.NoticeRulesActivated,
		postoffice.NoticeSkillChanged, postoffice.NoticeMCPChanged, postoffice.NoticeToolDisabled, postoffice.NoticeToolEnabled:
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
	if p.h.rebaseRememberTool(id) {
		sent = true
	}
	return core.TurnPrepared{Changed: sent}, nil
}

func (h *Harness) rebaseWorkspaceContext(ctx context.Context, id string, tail []models.Message) bool {
	if h.cfg.Versions == nil {
		return false
	}
	now := h.cfg.Versions(models.SessionID(id))
	if now.ContextText == "" || lastFullWorkspaceContext(tail) == now.ContextText {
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

func (h *Harness) hasPendingClosed(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.closed[id]) > 0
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

// sendClosed signals a change without repeating the file list frozen into
// the Segment. Skills and running tasks remain transient notices.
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
	letter, ok := postoffice.SegmentClosed(id, segment.Number, done.Ledger(), h.runningTasks(id))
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
