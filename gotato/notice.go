package gotato

import (
	"context"
	"strings"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// The kinds of notice Gotato sends itself. They are reserved: a service names
// its own kinds, and Session.Notice refuses these.
const (
	// NoticeContinue: the last reply did not finish, because it hit the
	// output limit, so go on.
	NoticeContinue = "continue"
	// NoticeTimeAway: the user was away; how long it has been, and the time now.
	NoticeTimeAway = "time_away"
)

// ReservedNoticeKind reports whether kind is one of Gotato's own.
func ReservedNoticeKind(kind string) bool {
	switch kind {
	case NoticeContinue, NoticeTimeAway:
		return true
	}
	return false
}

// Queued returns the queue entry of the pending notice, for requeue.
func (p PendingNotice) Queued() Queued {
	message := newNotice(p.Source, p.Kind, p.Text)
	message.ID = p.MessageID
	return queuedNotice(message, p.Number)
}

// newNotice returns a notice Message holding text. The text is kept as it is;
// ForModel writes it into the request as <notice kind="…">text</notice>.
func newNotice(source models.NoticeSource, kind, text string) models.Message {
	return models.Message{
		Role:   models.RoleNotice,
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		Notice: &models.NoticeInfo{Kind: kind, Source: source},
	}
}

// renderNotice is the tagged text a notice reaches the model as. The kind and
// the text are escaped, so neither can close the tag or open another.
func renderNotice(message models.Message) string {
	kind := ""
	if message.Notice != nil {
		kind = message.Notice.Kind
	}
	kind = strings.NewReplacer(`"`, "&quot;", "<", "&lt;", ">", "&gt;", "\n", " ").Replace(kind)
	return "<" + TagNotice + ` kind="` + kind + `">` + text.EscapeTags(models.TextOf(message)) + "</" + TagNotice + ">"
}

// Notice queues a notice from your service or an extension and returns the
// number of its notice_queued Event; it never waits for the model. The notice
// goes into the Transcript right before the next model call, after the Tool
// Results or the prompt that call follows, in the order it arrived among
// Steers. It starts no Run and no Round, and never keeps a Run going: with no
// Run, or a Run that settles first, it waits for the next one. kind is your
// own label, which Gotato keeps and does not read; Gotato's own kinds are
// reserved and refused. The queue is bounded by CoreLimits.MaxNotices.
func (a *Session) Notice(ctx context.Context, kind, text string) (uint64, error) {
	if ReservedNoticeKind(kind) {
		return 0, runtimeError(models.CodeInvalidArgument, "Notice", "notice kind "+kind+" is reserved", nil)
	}
	return a.queueNotice(ctx, newNotice(models.NoticeSourceService, kind, text))
}

// queueNotice queues a notice Message, of any source and kind, as Notice does.
// It is for the host that speaks for Gotato, such as the host layer's
// time_away; a service's own notice goes through Notice.
func (a *Session) queueNotice(ctx context.Context, message models.Message) (uint64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if message.Role != models.RoleNotice || message.Notice == nil {
		return 0, runtimeError(models.CodeInvalidArgument, "Notice", "a notice needs the role notice and its info", nil)
	}
	if strings.TrimSpace(message.Notice.Kind) == "" {
		return 0, runtimeError(models.CodeInvalidArgument, "Notice", "notice kind is empty", nil)
	}
	if !hasContent(message) {
		return 0, runtimeError(models.CodeInvalidArgument, "Notice", "notice is empty", nil)
	}
	if err := a.admissionError("Notice"); err != nil {
		return 0, err
	}
	message = message.Clone()
	if message.ID == "" {
		message.ID = models.MessageID(nextID("message"))
	}
	reject := func(why string, err error) (uint64, error) {
		// [LIMITATION] the message_rejected is best effort: the caller already gets the error.
		_ = a.writeNow(context.Background(), MessageRejected{Header: a.nowHeader(), MessageID: message.ID, Source: MessageSourceNotice, Why: why})
		return 0, err
	}
	// [CONTRACT] a Notice that is told "queued" must not be refused later at the boundary for its size.
	if err := controlSizeError(a.def.limits, message, "Notice"); err != nil {
		return reject("too_large", err)
	}
	// The place is reserved before the Event is written, and held meanwhile.
	if !a.queue.reserve(kindNotice) {
		return reject("queue_full", runtimeError(models.CodeLimitExceeded, "Notice", "notice queue is full", nil))
	}
	written, werr := a.writeEvents(ctx, []Event{NoticeQueued{
		Header: a.nowHeader(), MessageID: message.ID, NoticeKind: message.Notice.Kind,
		Source: message.Notice.Source, Text: models.TextOf(message),
	}})
	if werr != nil {
		a.queue.release(kindNotice)
		return 0, werr
	}
	number := written[0].Head().Number
	// [LIVENESS] a Notice queued after the last drop pass would wait in the queue forever.
	if !a.queue.fill(control{message: message, source: MessageSourceNotice, kind: kindNotice, number: number}) {
		// The Session closed while the notice was being written: no pass
		// is left to drop it.
		return 0, a.dropAfterQueued(message.ID, MessageSourceNotice, "session_closed", runtimeError(models.CodeSessionClosed, "Notice", "Session is closed", nil))
	}
	return number, nil
}

// commitNotice commits the notice Message of item and stores its
// NoticeCommitted. The number of item is the notice_queued it came from, 0
// when there is none. taken is the lease the notice was taken under, nil for
// one that never waited.
func (a *Session) commitNotice(ctx context.Context, runID models.RunID, turn models.TurnNumber, item control, taken *lease) *models.RuntimeError {
	message, number := item.message, item.number
	if message.ID == "" {
		message.ID = models.MessageID(nextID("message"))
	}
	message.RunID = runID
	if err := a.commitMessage(message); err != nil {
		a.dropUncommitted(runID, turn, message.ID, MessageSourceNotice, taken)
		return asRuntimeError(err)
	}
	taken.done()
	a.stage(NoticeCommitted{Header: NewHeader(a.def.id, runID, turn), Message: message.Clone(), Queued: number})
	return a.flush(ctx)
}

// commitQueuedNotices commits every notice that waits, in order: right before
// a model call.
func (a *Session) commitQueuedNotices(ctx context.Context, runID models.RunID, turn models.TurnNumber) *models.RuntimeError {
	taken := a.queue.takeNotices()
	// [DATA-LOSS] a notice taken and not committed goes back to the queue, whatever stops the commits.
	defer taken.putBack()
	for _, queued := range taken.items {
		if err := a.commitNotice(ctx, runID, turn, queued, taken); err != nil {
			return err
		}
	}
	return nil
}
