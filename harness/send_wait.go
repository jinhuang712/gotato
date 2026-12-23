package harness

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// sendWaitTimeout bounds how long a send in wait mode holds its caller once
// the message is delivered. SendArgs.Mode states it to the model.
const sendWaitTimeout = 60 * time.Second

// sendWait is one send call that waits for its reply.
type sendWait struct {
	// token names the wait in the reply_to of a reply.
	token  string
	caller string
	target string
	// settled takes the one outcome. It has room for it, so settling never blocks.
	settled chan sendOutcome
}

// sendOutcome is the reply to a waiting send, or why there is none.
type sendOutcome struct {
	reply   string
	missing string
}

// sendWaits holds what Sessions wait for each other: the sends that wait for a
// reply, and the spawn calls that wait for their child. A send leaves open in
// the same step that settles it, so it takes one outcome at most.
type sendWaits struct {
	mu   sync.Mutex
	open map[string]*sendWait
	// spawns holds the caller of each child a spawn call waits for. No reply
	// settles one: the child's Run does.
	spawns map[string]string
	// timeout is sendWaitTimeout, apart from tests.
	timeout time.Duration
}

func newSendWaits() *sendWaits {
	return &sendWaits{open: map[string]*sendWait{}, spawns: map[string]string{}, timeout: sendWaitTimeout}
}

// begin opens a wait of caller for target. It refuses one that closes a circle
// of Sessions waiting for each other.
func (s *sendWaits) begin(caller, target string) (*sendWait, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waitsForLocked(target, caller, map[string]bool{}) {
		return nil, false
	}
	// [CONTRACT] The token is random: a provider repeats its call IDs, and a counter would after a restart.
	wait := &sendWait{token: rand.Text(), caller: caller, target: target, settled: make(chan sendOutcome, 1)}
	s.open[wait.token] = wait
	return wait, true
}

// beginSpawn records that caller waits for child, a new Session, so it closes
// no circle. endSpawn takes it back.
func (s *sendWaits) beginSpawn(caller, child string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spawns[child] = caller
}

func (s *sendWaits) endSpawn(child string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.spawns, child)
}

// awaitsSpawn reports whether a spawn call waits for child.
func (s *sendWaits) awaitsSpawn(child string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, awaited := s.spawns[child]
	return awaited
}

// waitsForLocked reports whether from is to, or waits for it directly or
// through other Sessions. seen holds the Sessions the walk visited. The caller
// holds mu.
func (s *sendWaits) waitsForLocked(from, to string, seen map[string]bool) bool {
	if from == to {
		return true
	}
	// [LIVENESS] Parallel waits for one Session are as many paths to it, and walking each would double the work at every step.
	if seen[from] {
		return false
	}
	seen[from] = true
	for _, wait := range s.open {
		if wait.caller == from && s.waitsForLocked(wait.target, to, seen) {
			return true
		}
	}
	for child, caller := range s.spawns {
		if caller == from && s.waitsForLocked(child, to, seen) {
			return true
		}
	}
	return false
}

// reply settles the wait token names with text, and reports whether it did. It
// must come from the wait's target and go to its caller.
func (s *sendWaits) reply(token, from, to, text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	wait := s.open[token]
	if wait == nil || wait.target != from || wait.caller != to {
		return false
	}
	s.settleLocked(wait, sendOutcome{reply: text})
	return true
}

// abandon settles every wait for target, which will not reply because of why.
func (s *sendWaits) abandon(target, why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, wait := range s.open {
		if wait.target == target {
			s.settleLocked(wait, sendOutcome{missing: why})
		}
	}
}

func (s *sendWaits) settleLocked(wait *sendWait, outcome sendOutcome) {
	delete(s.open, wait.token)
	wait.settled <- outcome
}

// end closes the wait to any later reply, and returns the outcome when one
// settled it before and nobody read it.
func (s *sendWaits) end(wait *sendWait) (sendOutcome, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, wait.token)
	select {
	case outcome := <-wait.settled:
		return outcome, true
	default:
		return sendOutcome{}, false
	}
}

// sendAndWait delivers req and returns the reply as the result of the call.
func (h *Harness) sendAndWait(ctx context.Context, callerID string, req validatedSend) models.ToolResult {
	off, err := h.SubagentsDisabled(models.SessionID(req.to))
	if err != nil {
		return failedToolResult("Cannot read target session: " + err.Error())
	}
	if off {
		return failedToolResult(fmt.Sprintf("Target session %s cannot reply: subagents are disabled for it.", req.to))
	}
	// [CONCURRENCY] The wait is open before the message leaves, so a target that answers at once finds it.
	wait, ok := h.orch.waits.begin(callerID, req.to)
	if !ok {
		return failedToolResult(fmt.Sprintf("Target session %s is itself waiting for you, directly or through another session, so it cannot reply. Answer the message you have, put what you need in your final reply, or send without mode wait.", req.to))
	}
	// [LIVENESS] Every way out closes the wait, so a late reply is refused and not taken for delivered.
	defer h.orch.waits.end(wait)
	req.token = wait.token
	result, started := h.dispatchSend(ctx, callerID, req)
	if result.Status != models.ToolResultStatusOK {
		return result
	}
	outcome := h.awaitReply(ctx, wait, started)
	text := outcome.reply
	if outcome.missing != "" {
		text = fmt.Sprintf("Message delivered to %s, but its reply is missing: %s.", req.to, outcome.missing)
		result.Status, result.SafeError = models.ToolResultStatusFailed, text
		if ctx.Err() != nil {
			result.Status = models.ToolResultStatusCanceled
		}
	}
	// [CONTRACT] Of a call whose Run was stopped, core stores the Content and not the SafeError, and the caller must still know the message went out.
	result.Content = []models.ContentPart{{Kind: models.ContentKindText, Text: text}}
	return result
}

// awaitReply waits for the outcome of a delivered send, which started a Run of
// its target or none. Giving up ends the wait alone: the target keeps the
// message and its Run.
func (h *Harness) awaitReply(ctx context.Context, wait *sendWait, started *launchHandle) sendOutcome {
	timer := time.NewTimer(h.orch.waits.timeout)
	defer timer.Stop()
	var ended <-chan runOutcome
	if started != nil {
		ended = started.done
	}
	var missing string
	for missing == "" {
		select {
		case outcome := <-wait.settled:
			return outcome
		case outcome := <-ended:
			ended = nil
			missing = h.brokenRun(wait.target, outcome)
		case <-timer.C:
			missing = fmt.Sprintf("none arrived within %s. The session may still act on the message, so do not resend it", h.orch.waits.timeout)
		case <-ctx.Done():
			missing = "this call was canceled"
		case <-h.streamCtx.Done():
			// [LIVENESS] A drain refuses every send, the reply too, so waiting on would only hold the drain up.
			missing = "the daemon is shutting down"
		}
	}
	// [CONCURRENCY] A reply accepted while the wait gave up counts: its sender was told it arrived.
	if outcome, settled := h.orch.waits.end(wait); settled {
		return outcome
	}
	return sendOutcome{missing: missing}
}

// brokenRun says why the Run a message started will not reply to it, or nothing
// while a reply may still come: from a Run after one that completed, or from
// the Run that follows a broken one with the messages it left.
func (h *Harness) brokenRun(target string, outcome runOutcome) string {
	// [CONTRACT] What the Run wrote is not a reply, so none of it is told.
	outcome.response.FinalText = ""
	status, why := outcome.report()
	// [CONCURRENCY] The admission is released before the outcome is out, unless a following Run took it over.
	if status == core.RunStatusCompleted || h.isAdmitted(target) {
		return ""
	}
	return strings.TrimSuffix(fmt.Sprintf("the Run it started ended with %s: %s", status, why), ": ")
}

// replyToSend hands req to the waiting send it names, as that call's result.
func (h *Harness) replyToSend(callerID string, req validatedSend) models.ToolResult {
	// [CONTRACT] A reply that matches no wait is refused and never sent as an ordinary message: the sender must know nobody read it.
	if !h.orch.waits.reply(req.token, callerID, req.to, req.message) {
		return failedToolResult(fmt.Sprintf("Nothing was sent: reply_to %q matches no send waiting for you from session %s. It timed out, was answered already, or was copied wrong. To send this as an ordinary message, omit reply_to.", req.token, req.to))
	}
	return models.ToolResult{
		Status:   models.ToolResultStatusOK,
		Metadata: map[string]string{contract.MetaTarget: req.to, contract.MetaReplyTo: req.token},
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: fmt.Sprintf("Reply returned to %s, which was waiting for it.", req.to)}},
	}
}
