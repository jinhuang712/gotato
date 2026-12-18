package core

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
	// NoticeReplyCutOff: the reply right before it was cut off, and why. A
	// Cut-off reply is sent to the model only with this notice after it.
	NoticeReplyCutOff = "reply_cut_off"
)

// ReservedNoticeKind reports whether kind is one of Gotato's own.
func ReservedNoticeKind(kind string) bool {
	switch kind {
	case NoticeContinue, NoticeTimeAway, NoticeReplyCutOff:
		return true
	}
	return false
}

// [CONTRACT] the texts of the reply_cut_off notice are fixed: the model reads them, and a Record keeps them as they were written.
const (
	// cutOffAskedText: an Interrupt or a stop of the Run cut the reply.
	cutOffAskedText = "The reply above was cut off here due to user interrupt."
	// cutOffStreamText: the Model's stream failed, or ended with no end of
	// its own, and the Run failed with it.
	cutOffStreamText = "The reply above was cut off here due to a stream error."
	// cutOffDeadlineText: a deadline of the call or of the Run ended it.
	cutOffDeadlineText = "The reply above was cut off here due to a time limit."
	// cutOffText: the reply was cut and Gotato knows no more, as when the
	// caller's context ended or the Instance that wrote the reply stopped.
	cutOffText = "The reply above was cut off here."
)

// cutOffNotice is the notice that follows cut, a Cut-off reply, and tells the
// model why the reply stops there. cause is the code the model call ended
// with, and asked says that an Interrupt or a stop of the Run asked for the
// cut. It reports false for a reply that gets no notice.
func cutOffNotice(cut models.Message, cause models.ErrorCode, asked bool) (models.Message, bool) {
	// [IMPORTANT] a reply of white space alone gets no notice, so it is never sent: a provider refuses a request that holds one.
	if strings.TrimSpace(models.TextOf(cut)) == "" {
		return models.Message{}, false
	}
	told := cutOffText
	switch {
	case asked:
		told = cutOffAskedText
	case cause == models.CodeModelFailure, cause == models.CodeModelProtocolFailure:
		told = cutOffStreamText
	case cause == models.CodeDeadlineExceeded:
		told = cutOffDeadlineText
	}
	notice := newNotice(models.NoticeSourceGotato, NoticeReplyCutOff, told)
	notice.RunID = cut.RunID
	return notice, true
}

// cutOffHidden reports whether messages[i] was cut off mid-stream and is not
// sent to the model: no notice of its cut follows it. Such a reply is one
// whose stream was sent again, so the reply after it is the answer, or one a
// Record kept before Gotato told a cut.
func cutOffHidden(messages []models.Message, i int) bool {
	if messages[i].StopReason != models.StopReasonCutOff {
		return false
	}
	if i+1 >= len(messages) {
		return true
	}
	next := messages[i+1]
	return next.Role != models.RoleNotice || next.Notice == nil || next.Notice.Kind != NoticeReplyCutOff || next.Notice.Source != models.NoticeSourceGotato
}

// Queued returns the queue entry of the pending notice, for requeue.
func (p PendingNotice) Queued() Queued {
	message := newNotice(p.Source, p.Kind, p.Text)
	message.ID = p.MessageID
	return queuedNotice(message, p.Number)
}

// newNotice returns a notice Message holding text. The text is kept as it is;
// ForModel writes it into the request as <system:kind>text</system:kind>.
func newNotice(source models.NoticeSource, kind, text string) models.Message {
	return models.Message{
		Role:   models.RoleNotice,
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		Notice: &models.NoticeInfo{Kind: kind, Source: source},
	}
}

// renderNotice is the tagged text a notice reaches the model as: its text in
// a tag named for its kind (text.SystemTag). The text is escaped, and the kind
// is a tag name, so neither can close the tag or open another.
func renderNotice(message models.Message) string {
	kind := ""
	if message.Notice != nil {
		kind = message.Notice.Kind
	}
	tag := text.SystemTag(kind)
	return "<" + tag + ">" + text.EscapeTags(models.TextOf(message)) + "</" + tag + ">"
}

// Notice queues a notice from your service or an extension and returns the
// number of its notice_queued Event; it never waits for the model. The notice
// goes into the Transcript right before the next model call, after the Tool
// Results or the prompt that call follows, in the order it arrived among
// Steers. It starts no Run and no Round, and never keeps a Run going: with no
// Run, or a Run that settles first, it waits for the next one. kind is your
// own label, and the model reads it as the name of the notice's tag, so it
// holds only ASCII letters, digits, "_" and "-"; Gotato's own kinds are
// reserved and refused. The queue is bounded by Limits.MaxNotices.
func (a *Session) Notice(ctx context.Context, kind, text string) (uint64, error) {
	if ReservedNoticeKind(kind) {
		return 0, runtimeError(models.CodeInvalidArgument, "Notice", "notice kind "+kind+" is reserved", nil)
	}
	return a.queueNotice(ctx, newNotice(models.NoticeSourceService, kind, text))
}

// noticeError is why message cannot be queued as a notice, or nil: it needs
// the role and the info of a notice, a kind that can name its tag, and text.
func noticeError(message models.Message) error {
	why := ""
	switch {
	case message.Role != models.RoleNotice || message.Notice == nil:
		why = "a notice needs the role notice and its info"
	case strings.TrimSpace(message.Notice.Kind) == "":
		why = "notice kind is empty"
	case !text.IsTagName(message.Notice.Kind):
		why = "notice kind holds a character other than a letter, a digit, _ or -"
	case !hasContent(message):
		why = "notice is empty"
	default:
		return nil
	}
	return runtimeError(models.CodeInvalidArgument, "Notice", why, nil)
}

// queueNotice queues a notice Message, of any source and kind, as Notice does.
// It is for the host that speaks for Gotato, such as the host layer's
// time_away; a service's own notice goes through Notice.
func (a *Session) queueNotice(ctx context.Context, message models.Message) (uint64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := noticeError(message); err != nil {
		return 0, err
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
	number := noticeQueuedNumber(written, message.ID)
	// [LIVENESS] a Notice queued after the last drop pass would wait in the queue forever.
	if !a.queue.fill(control{message: message, source: MessageSourceNotice, kind: kindNotice, number: number}) {
		// The Session closed while the notice was being written: no pass
		// is left to drop it.
		return 0, a.dropAfterQueued(message.ID, MessageSourceNotice, "session_closed", runtimeError(models.CodeSessionClosed, "Notice", "Session is closed", nil))
	}
	return number, nil
}

// noticeQueuedNumber returns the Event number of the NoticeQueued Event for id
// inside a written batch (which may flush earlier buffered Record Events first).
func noticeQueuedNumber(events []Event, id models.MessageID) uint64 {
	for _, ev := range events {
		if queued, ok := ev.(NoticeQueued); ok && queued.MessageID == id {
			return queued.Number
		}
	}
	return 0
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
