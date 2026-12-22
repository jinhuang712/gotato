package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

const peekDescription = "Read what another Session in the same collaboration group has said and done, without messaging or waking it. " +
	"Returns JSON with entries oldest first: the latest ones, or those before or after a sequence. " +
	"follow waits for something new, and an empty page then means there was nothing yet."

// peekFollowWait is the longest a follow waits for something new.
const peekFollowWait = 30 * time.Second

// peekTool builds the Harness's tool that reads another Session.
func (h *Harness) peekTool() models.Tool {
	schema, err := models.NewFuncTool(contract.ToolPeek, peekDescription,
		func(context.Context, contract.PeekArgs) (string, error) { return "", nil })
	if err != nil {
		panic(fmt.Sprintf("harness: build %s: %v", contract.ToolPeek, err))
	}
	spec := schema.Spec()
	spec.Effect = models.ToolEffectRead
	spec.Sequential = false
	return &proxyTool{spec: spec, run: h.runPeek}
}

func (h *Harness) runPeek(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	return h.peek(ctx, use, peekFollowWait), nil
}

// peek answers one call, in which a follow waits as long as wait.
func (h *Harness) peek(ctx context.Context, use models.ToolUse, wait time.Duration) models.ToolResult {
	callerID := string(use.SessionID)
	caller, err := h.facts(ctx, callerID)
	if err != nil {
		return failedToolResult("Cannot read caller session: " + err.Error())
	}
	if caller.noSubagents {
		return failedToolResult("Subagents are disabled for this session.")
	}
	var args contract.PeekArgs
	if err := json.Unmarshal(use.Arguments, &args); err != nil {
		return failedToolResult("Invalid peek arguments: " + err.Error())
	}
	args, errMsg := validatePeek(callerID, args)
	if errMsg != "" {
		return failedToolResult(errMsg)
	}
	page, err := h.readPeer(ctx, caller.collabGroup, args, wait)
	if err != nil {
		return peekFailure(ctx, args.SessionID, err)
	}
	return models.ToolResult{
		Status:  models.ToolResultStatusOK,
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: page}},
	}
}

func validatePeek(callerID string, args contract.PeekArgs) (contract.PeekArgs, string) {
	args.SessionID = strings.TrimSpace(args.SessionID)
	if args.Limit == 0 {
		args.Limit = contract.PeekDefaultLimit
	}
	switch {
	case args.SessionID == "":
		return args, "session_id is required."
	case args.SessionID == callerID:
		return args, "cannot peek at the same session."
	case args.Limit < 1 || args.Limit > contract.PeekMaxLimit:
		return args, fmt.Sprintf("limit must be from 1 to %d.", contract.PeekMaxLimit)
	case args.Before != nil:
		return args, validatePeekBefore(args)
	}
	return args, ""
}

// validatePeekBefore checks a call that pages back, which excludes what goes forward.
func validatePeekBefore(args contract.PeekArgs) string {
	switch {
	case args.After != nil:
		return "use before or after, not both."
	case args.Follow:
		return "follow waits for newer entries; use it with after or alone, not with before."
	case *args.Before == 0:
		return "before must be a sequence above 0."
	}
	return ""
}

// sameCollabGroup is the rule of send and peek: two Sessions reach each other
// in one collaboration group, and a Session of no group reaches none.
func sameCollabGroup(caller, target string) bool { return caller != "" && caller == target }

var (
	errPeekGroup = errors.New("harness: the peer is of another collaboration group")
	errPeekPast  = errors.New("harness: the cursor is past the peer's last entry")
)

// peekFailure is what the caller is told of a read that failed.
func peekFailure(ctx context.Context, target string, err error) models.ToolResult {
	switch {
	case ctx.Err() != nil:
		return models.ToolResult{Status: models.ToolResultStatusCanceled, SafeError: "Peek was canceled."}
	case errors.Is(err, errPeekGroup):
		return failedToolResult(fmt.Sprintf("Target session %s is not in the same collaboration group.", target))
	case errors.Is(err, errPeekPast):
		return failedToolResult(fmt.Sprintf("after is past the end of session %s. Use the after of an earlier page, or leave it out.", target))
	case isNotFound(err), errors.Is(err, host.ErrCannotResume):
		return failedToolResult(fmt.Sprintf("Target session %s does not exist, or was replaced while it was read.", target))
	case errors.Is(err, io.EOF):
		return failedToolResult("Cannot peek: the daemon is shutting down.")
	}
	return failedToolResult("Cannot read target session: " + err.Error())
}

// readPeer reads the page args ask for, and returns its JSON.
func (h *Harness) readPeer(ctx context.Context, group string, args contract.PeekArgs, wait time.Duration) (string, error) {
	log, err := h.peerLog(ctx, args.SessionID, group)
	if err != nil {
		return "", err
	}
	if args.After != nil && *args.After > log.view.head() {
		return "", errPeekPast
	}
	if args.Follow {
		if args.After == nil {
			// [CONTRACT] the last entry shown, not the head: what a rewind brings back between them is new to the caller.
			last := log.view.last()
			args.After = &last
		}
		if err := h.awaitPeer(ctx, log, *args.After, wait); err != nil {
			return "", err
		}
	}
	return peekJSON(log.view.entries, args)
}

// peerLog is a Session as a peer reads it, all from the one Record that epoch
// names.
type peerLog struct {
	id    string
	epoch string
	view  *peekView
}

// peerLog reads the whole log of a Session of group. It opens nothing and
// writes nothing, so the Session stays as idle as it was.
func (h *Harness) peerLog(ctx context.Context, id, group string) (peerLog, error) {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return peerLog{}, err
	}
	// [SECURITY] the group is that of the Record read: cached facts may be those of a Session since deleted, whose ID another took.
	if !sameCollabGroup(group, doc.Metadata[contract.SessionCollabGroup]) {
		return peerLog{}, errPeekGroup
	}
	events := doc.Events
	if len(events) > 0 && events[0].Head().Number > 1 {
		// The Document holds only the last Events of a long Session.
		earlier, err := h.eventsBefore(ctx, id, doc.RecordEpoch, events[0].Head().Number)
		if err != nil {
			return peerLog{}, err
		}
		events = append(earlier, events...)
	}
	return peerLog{id: id, epoch: doc.RecordEpoch, view: newPeekView(events)}, nil
}

// eventsBefore reads the stored Events before number first, from the Record
// that epoch names.
func (h *Harness) eventsBefore(ctx context.Context, id, epoch string, first uint64) ([]core.Event, error) {
	stream, err := h.runner.StreamSession(ctx, id, host.StreamFrom{RecordEpoch: epoch})
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	var events []core.Event
	for {
		event, err := stream.Next(ctx)
		if err != nil {
			return nil, err
		}
		if event.Class() != core.EventClassStored {
			continue
		}
		if event.Head().Number >= first {
			return events, nil
		}
		events = append(events, event)
	}
}

// awaitPeer returns once the view of log holds an entry newer than after, or
// with none when wait passes or the Daemon drains first.
func (h *Harness) awaitPeer(ctx context.Context, log peerLog, after uint64, wait time.Duration) error {
	if log.view.last() > after {
		return nil
	}
	waiting, stop := context.WithTimeout(ctx, wait)
	defer stop()
	// [LIVENESS] a drain waits for the caller's Run, which would wait here for a peer that is stopping too.
	defer context.AfterFunc(h.streamCtx, stop)()
	err := h.followPeer(waiting, log, after)
	if ctx.Err() == nil && (errors.Is(err, waiting.Err()) || errors.Is(err, io.EOF)) {
		return nil
	}
	return err
}

// followPeer adds to the view of log what its Record is given, until the view
// holds an entry newer than after.
func (h *Harness) followPeer(ctx context.Context, log peerLog, after uint64) error {
	stream, err := h.runner.StreamSession(ctx, log.id, host.StreamFrom{After: log.view.head(), RecordEpoch: log.epoch})
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	for log.view.last() <= after {
		event, err := stream.Next(ctx)
		if err != nil {
			return err
		}
		if event.Class() == core.EventClassStored {
			log.view.add(event)
		}
	}
	return nil
}
