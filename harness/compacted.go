package harness

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// noteClosed hands the post office the letter of a Segment that closed in the
// middle of a Run, and keeps one that closed between two Runs for the next: a
// notice written now would cut a merge that follows the Segment, or hold the
// Session as a Run is about to take it. A merged Segment has no letter: those
// of the Segments it stands for are kept.
func (h *Harness) noteClosed(id string, segment core.Segment) {
	if len(segment.Merged) > 0 || segment.Source.FromNumber == 0 {
		return
	}
	h.mu.Lock()
	running := h.running[id] != ""
	if !running {
		if h.closed == nil {
			h.closed = map[string][]core.Segment{}
		}
		h.closed[id] = append(h.closed[id], segment)
	}
	h.mu.Unlock()
	if running {
		// [LIVENESS] the letter is sent beside the watch, which reads every Session.
		h.letters.Go(func() {
			// [LIMITATION] a letter that cannot be written is lost: the Recap and read_result still lead to the same facts.
			_ = h.sendClosed(h.ctx, id, segment)
		})
	}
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
