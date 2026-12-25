package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// defaultTimeAway is how long a Session must have been idle before a message
// that starts a Run is followed by a time_away notice.
const defaultTimeAway = 30 * time.Minute

// NoticeRequest is one notice from your service for a Session.
type NoticeRequest struct {
	SessionID string
	// Kind is your own short label, for your own counting. Gotato keeps it and
	// does not read it; its own kinds (core.NoticeContinue and the others)
	// are reserved.
	Kind string
	// Text is what the model reads.
	Text string
	// Parts is Text in pieces, for a notice that a program reads too. Each is a
	// text Part, and what you put in its Metadata stays in the Record and never
	// reaches the model. A key under ReservedPrefix fails the request with
	// ErrReservedKey. A request holds Text or Parts, and not both.
	Parts []models.ContentPart
}

// NoticeResult says that a notice was accepted.
type NoticeResult struct {
	SessionID string `json:"session_id"`
	// Number is the number of the notice's notice_queued Event in the
	// Session's Record.
	Number uint64 `json:"number"`
	// MessageID names the notice in the Events that follow it
	// (notice_committed, message_dropped).
	MessageID string `json:"message_id"`
}

// Notice tells the model something that is not the user's words. It queues the
// notice and returns at once with the number of its notice_queued Event; it
// never waits for the model, starts no Run and keeps none going.
//
//   - When a Run is going on this Instance, the notice goes to its live
//     Session and is committed right before the Run's next model call, after
//     the Tool Results or the prompt that call follows.
//   - When a Run is going on another live Instance, Notice returns not_writer
//     (NotRun, Retryable) with the writer's advertised address, as Send does.
//   - When no Run is going, this Instance writes the notice_queued Event (it
//     takes the Session over for that write, as Compact does). The Event is in
//     the Record, with the notice's text: the Session's next Run, on any
//     Instance, queues the notices the Record holds as queued and not
//     committed, in order, and they go in after its prompt.
//
// A notice a Run left in its queue when it settled, or when it was stopped,
// waits the same way. The Session's queue is bounded by Limits.MaxNotices
// of its Agent.
func (r *Runner) Notice(ctx context.Context, request NoticeRequest) (NoticeResult, error) {
	if err := request.validate(); err != nil {
		return NoticeResult{}, err
	}
	if r.Draining() {
		return NoticeResult{}, ErrDraining
	}
	number, id, err := r.writeNotice(ctx, request)
	if err != nil {
		return NoticeResult{}, err
	}
	return NoticeResult{SessionID: request.SessionID, Number: number, MessageID: string(id)}, nil
}

// validate refuses a request no notice can be made of.
func (request NoticeRequest) validate() error {
	var problem string
	switch {
	case strings.TrimSpace(request.SessionID) == "":
		problem = "session ID is required"
	case strings.TrimSpace(request.Kind) == "":
		problem = "notice kind is required"
	case !text.IsTagName(request.Kind):
		problem = "notice kind holds a character other than a letter, a digit, _ or -"
	case core.ReservedNoticeKind(request.Kind):
		problem = "notice kind " + request.Kind + " is reserved"
	default:
		return request.validateParts()
	}
	return notRunError(models.ErrorOf(models.CodeInvalidArgument, problem))
}

// validateParts refuses a request with no text, or with parts a notice does not
// take.
func (request NoticeRequest) validateParts() error {
	var problem string
	switch {
	case request.Text != "" && len(request.Parts) > 0:
		problem = "a notice takes text or parts, not both"
	case slices.ContainsFunc(request.Parts, func(part models.ContentPart) bool { return part.Kind != models.ContentKindText }):
		problem = "a notice takes text parts only"
	case strings.TrimSpace(models.TextOf(request.message())) == "":
		problem = "notice text is required"
	default:
		for _, part := range request.Parts {
			if err := refuseReserved(part.Metadata); err != nil {
				return err
			}
		}
		return nil
	}
	return notRunError(models.ErrorOf(models.CodeInvalidArgument, problem))
}

// message is the notice as the Record keeps it, with no ID yet.
func (request NoticeRequest) message() models.Message {
	parts := request.Parts
	if len(parts) == 0 {
		parts = textParts(request.Text)
	}
	return newNotice(models.NoticeSourceService, request.Kind, parts).Clone()
}

// writeNotice queues the notice with the Run that is going on this Instance,
// or else in the Record.
func (r *Runner) writeNotice(ctx context.Context, request NoticeRequest) (uint64, models.MessageID, error) {
	message := request.message()
	message.ID = newMessageID()
	handle, err := r.liveRun(ctx, request.SessionID)
	if err != nil {
		return 0, "", err
	}
	if handle != nil {
		number, err := handle.notice(ctx, message)
		if err == nil || !gone(err) {
			return number, message.ID, err
		}
		// The Run ended as the notice arrived: no Run is going.
	}
	if err := r.checkWriter(ctx, request.SessionID); err != nil {
		return 0, "", err
	}
	number, err := r.noticeBetweenRuns(ctx, request.SessionID, message)
	return number, message.ID, err
}

// notice puts a notice in the live Session's queue, or fails with
// invalid_state when the Run has no live Session any more.
func (h *runHandle) notice(ctx context.Context, message models.Message) (uint64, error) {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	if h.live == nil {
		return 0, errRunOver
	}
	return queueNotice(ctx, h.live, message)
}

// noticeBetweenRuns writes the notice_queued Event of a notice that finds no
// Run going. The Record keeps it for the Session's next Run.
func (r *Runner) noticeBetweenRuns(ctx context.Context, id string, message models.Message) (uint64, error) {
	var number uint64
	err := r.withClaim(ctx, id, QueuePolicyWait, func(c *claimed) error {
		limit, err := c.noticeLimit(ctx)
		if err != nil {
			return err
		}
		number, err = writeNoticeQueued(ctx, c.writer, message, limit)
		return err
	})
	if number == 0 {
		return 0, err
	}
	// [CONTRACT] a notice that is stored reaches the model, also when the release after it failed: that is reported by its Event and repaired, and a caller told of it would send the notice again.
	return number, nil
}

// noticeLimit is how many notices may wait in the Session: its Agent's limit,
// and the default for an Agent that is not known.
func (c *claimed) noticeLimit(ctx context.Context) (int, error) {
	agent, err := c.agentProfile(ctx)
	if err != nil && !errors.Is(err, ErrUnknownAgent) {
		return 0, err
	}
	if agent.Limits == nil {
		return maxNotices(core.Limits{}), nil
	}
	return maxNotices(*agent.Limits), nil
}

// writeNoticeQueued writes the notice_queued Event of a notice, unless the
// Session already holds limit notices, and returns the Event's number.
func writeNoticeQueued(ctx context.Context, writer *store.Writer, message models.Message, limit int) (uint64, error) {
	if len(writer.Record().PendingNotices()) >= limit {
		return 0, notRunError(models.ErrorOf(models.CodeLimitExceeded, "the notice queue is full"))
	}
	// The Writer returns the Event with the number it stored it under.
	written, err := writer.Write(ctx, []core.Event{core.NoticeQueued{
		Header: sessionHeader(writer.Record().ID()), Message: message,
	}})
	for _, event := range written {
		if queued, ok := event.(core.NoticeQueued); ok {
			return queued.Number, err
		}
	}
	return 0, err
}

// queueTimeAway queues the time_away notice of a message that starts a Run
// after the Session was idle longer than the Agent's threshold. The idle time
// is read from the Record: from the end of its last Run to now, so a Session
// that was evicted, or loaded by another Instance, gets the notice the same. A
// Session that has never finished a Run has none.
func (r *Runner) queueTimeAway(ctx context.Context, agent profile.AgentProfile, rec *record.Record, live *core.Session) {
	last := rec.LastRunEnd()
	now := r.clock.Now()
	if r.timeAway < 0 || last.IsZero() || now.Sub(last) <= r.timeAway {
		return
	}
	location := agent.Compact.Location
	if location == nil {
		location = time.UTC
	}
	text := fmt.Sprintf("It has been %s since the last message. It is now %s.", away(now.Sub(last)), now.In(location).Format(time.RFC3339))
	// [LIMITATION] a time_away notice that is refused is dropped: it is not worth failing the Run for.
	_, _ = queueNotice(ctx, live, newNotice(models.NoticeSourceGotato, core.NoticeTimeAway, textParts(text)))
}

func textParts(text string) []models.ContentPart {
	return []models.ContentPart{{Kind: models.ContentKindText, Text: text}}
}

// day is the length of a day, the largest unit away names.
const day = 24 * time.Hour

// away says how long the user was away in whole minutes, hours or days: the
// largest unit that fits at least once, and "less than a minute" below that.
func away(d time.Duration) string {
	unit := func(n int64, name string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s", name)
		}
		return fmt.Sprintf("%d %ss", n, name)
	}
	switch {
	case d >= day:
		return unit(int64(d/day), "day")
	case d >= time.Hour:
		return unit(int64(d/time.Hour), "hour")
	case d >= time.Minute:
		return unit(int64(d/time.Minute), "minute")
	default:
		return "less than a minute"
	}
}
