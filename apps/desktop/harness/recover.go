package harness

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/record"
	"github.com/jinhuang712/gotato/store"
)

// The results a Daemon writes for the tool calls a stopped Daemon left with
// none.
const (
	// InterruptedToolResult answers a call that had started.
	InterruptedToolResult = "The Daemon stopped while this call ran, so it never finished. " +
		"It is not known whether the call took effect: look at the real state before you do it again."
	// NotRunToolResult answers a call that had not started.
	NotRunToolResult = "This call was not run: the Daemon stopped before it started."
)

// recoverWriter is the Instance name the Harness settles a stopped
// Daemon's Session under, apart from the Runner's own.
const recoverWriter = "desktop-recover"

// recoverRetry is how often the Harness looks again at a Session whose
// last holder still counts as alive.
const recoverRetry = time.Second

// causeInterrupted is the cause the runtime ends a Run with when it takes
// over a Session whose writer stopped during that Run.
const causeInterrupted = "interrupted"

// sessionsPrefix starts the runtime's routes of one Session.
const sessionsPrefix = "/v1/sessions/"

// openCall is a tool call a Record holds no result for.
type openCall struct {
	call    models.ToolCall
	header  gotato.Header
	started bool
}

// recovering serves next after settling the Session the path names, so a
// Client that reads or runs it sees it settled.
func (h *Harness) recovering(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, sessionsPrefix); ok {
			if id, _, _ := strings.Cut(rest, "/"); id != "" {
				h.settle(r.Context(), id)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// settle settles the Session once in the life of this Harness: a Run that
// a stopped Daemon left running is ended as interrupted, and each tool call
// it left without a result gets one. A Session whose last holder still
// counts as alive is settled once that holder lapses.
func (h *Harness) settle(ctx context.Context, id string) {
	h.settleMu.Lock()
	defer h.settleMu.Unlock()
	if h.settled[id] {
		return
	}
	done, err := h.settleNow(ctx, id)
	switch {
	case err != nil:
		// [FAILURE-CLASS] a Session that cannot be read now is settled on a later read.
		return
	case done:
		h.settled[id] = true
	case !h.waiting[id]:
		h.waiting[id] = true
		h.settles.Go(func() { h.settleLater(id) })
	}
}

// settleLater settles the Session once its last holder lapses, or stops
// with the Harness.
func (h *Harness) settleLater(id string) {
	ticker := time.NewTicker(recoverRetry)
	defer ticker.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
		}
		h.settleMu.Lock()
		done, err := h.settleNow(h.ctx, id)
		if done || err != nil {
			h.settled[id] = done
			delete(h.waiting, id)
		}
		h.settleMu.Unlock()
		if done || err != nil {
			return
		}
	}
}

// settleNow settles the Session if it needs it. It reports false, with no
// error, when the holder of a Session in use still counts as alive.
func (h *Harness) settleNow(ctx context.Context, id string) (bool, error) {
	// [WORKAROUND] the runtime answers a call a stopped writer left open only in memory, and a Client shows what is stored; the detour goes when the runtime stores that answer itself.
	rec, err := store.Open(ctx, h.records, id)
	if err != nil {
		return false, fmt.Errorf("harness: read session %s to settle it: %w", id, err)
	}
	running, suspect := unsettled(rec)
	if !suspect {
		return true, nil
	}
	// The holder is asked before the log is read, so a Session another
	// Daemon runs costs one small read a look.
	holder, busy := rec.Holder()
	if busy && holder.Instance == h.runner.Instance() {
		return true, nil
	}
	if busy {
		if alive, err := h.holderAlive(ctx, holder); alive || err != nil {
			return false, err
		}
	}
	events, err := store.StoredEvents(ctx, h.records, id, 0, 0)
	if err != nil {
		return false, fmt.Errorf("harness: read the log of session %s: %w", id, err)
	}
	calls := openCalls(events)
	if !running && len(calls) == 0 {
		return true, nil
	}
	return true, h.writeResults(ctx, id, calls)
}

// unsettled reports whether the Session's last Run never ended, and whether
// a stopped Daemon may have left the Session unsettled: that, or a last Run
// that ended as interrupted, whose calls may have no result.
func unsettled(rec *record.Record) (running, suspect bool) {
	runs := rec.Runs()
	if len(runs) == 0 {
		return false, false
	}
	last := runs[len(runs)-1]
	running = last.EndedAt.IsZero()
	return running, running || last.Error == causeInterrupted
}

// holderAlive reports whether the holder of a Session in use counts as
// alive, so that the Session is still its.
func (h *Harness) holderAlive(ctx context.Context, holder record.Claim) (bool, error) {
	if holder.Instance == "" {
		return false, nil
	}
	state, err := h.records.(store.Liveness).Instance(ctx, holder.Instance)
	if err != nil {
		return false, fmt.Errorf("harness: ask whether %s is alive: %w", holder.Instance, err)
	}
	return state.Alive, nil
}

// writeResults takes the Session over, which ends a Run left running as
// interrupted, and stores a result for each open call.
func (h *Harness) writeResults(ctx context.Context, id string, calls []openCall) error {
	// [DATA-LOSS] a Client that goes away does not cut the settling write short.
	ctx = context.WithoutCancel(ctx)
	writer, err := store.OpenWriter(ctx, h.records, id, recoverWriter)
	if err != nil {
		return fmt.Errorf("harness: open session %s to settle it: %w", id, err)
	}
	for _, c := range calls {
		writer.Record().Emit(interruptedResult(c))
	}
	if err := writer.Release(ctx); err != nil {
		return fmt.Errorf("harness: settle session %s: %w", id, err)
	}
	return nil
}

// interruptedResult is the stored result of an open call.
func interruptedResult(c openCall) gotato.ToolResultCommitted {
	text := NotRunToolResult
	if c.started {
		text = InterruptedToolResult
	}
	result := models.ToolResult{
		CallID: c.call.ID, Status: models.ToolResultStatusFailed, Executed: c.started, SafeError: text,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		Metadata: map[string]string{contract.MetaInterrupted: "true"},
	}
	message := models.Message{
		ID: models.MessageID("interrupted-" + string(c.call.ID)), RunID: c.header.RunID, Role: models.RoleToolResult,
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}, ToolResult: &result,
	}
	header := gotato.NewHeader(c.header.SessionID, c.header.RunID, c.header.Turn)
	return gotato.ToolResultCommitted{Header: header, Message: message, CallID: c.call.ID, Status: result.Status}
}

// openCalls returns the tool calls of events that have no result, in the
// order the replies asked for them.
func openCalls(events []gotato.Event) []openCall {
	var order []models.ToolCallID
	open := map[models.ToolCallID]*openCall{}
	add := func(call models.ToolCall, header gotato.Header) *openCall {
		if c, ok := open[call.ID]; ok {
			return c
		}
		open[call.ID] = &openCall{call: call, header: header}
		order = append(order, call.ID)
		return open[call.ID]
	}
	answered := map[models.ToolCallID]bool{}
	for _, event := range events {
		switch e := event.(type) {
		case gotato.ReplyEnded:
			for _, call := range e.Message.ToolCalls {
				add(call, e.Head())
			}
		case gotato.ToolStarted:
			add(models.ToolCall{ID: e.CallID, ToolID: e.ToolID}, e.Head()).started = true
		case gotato.ToolResultCommitted:
			answered[e.CallID] = true
		}
	}
	var out []openCall
	for _, id := range order {
		if !answered[id] {
			out = append(out, *open[id])
		}
	}
	return out
}
