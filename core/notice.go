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

// TruncatedContinuationText is the text of the continue notice a Run goes on
// with after a Turn stopped at the output limit without a Tool Call (see
// Limits.MaxTruncatedContinuations), when the reply held no text: the Model
// ran out of room while it reasoned.
const TruncatedContinuationText = "Your last reply hit the output limit before any text. Keep your reasoning short this time, " +
	"then call a tool or write your answer, going on from any part already written above."

// TruncatedContinuationMidText is the text of the continue notice when the
// reply stopped in the middle of its text. A Model told only that it was cut
// off begins its answer again; told where the text stops, it goes on from
// there.
const TruncatedContinuationMidText = "Your last reply hit the output limit mid-text. Go on exactly where the text stops, and repeat nothing."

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
	// [IMPORTANT] a reply of white space alone gets no notice, so ForModel leaves it out: no provider takes one, and the notice would speak of a reply that is not there.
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

// Queued returns the queue entry of the pending notice, for fillInbox.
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
		Parts:  textContent(text),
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
func (s *Session) Notice(ctx context.Context, kind, text string) (uint64, error) {
	if ReservedNoticeKind(kind) {
		return 0, runtimeError(models.CodeInvalidArgument, "Notice", "notice kind "+kind+" is reserved", nil)
	}
	return s.queueNotice(ctx, newNotice(models.NoticeSourceService, kind, text))
}

// noticeError is why message cannot be queued as a notice, or nil: it needs
// the role and the info of a notice, a kind that can name its tag, and text.
func noticeError(message models.Message) error {
	var why string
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
func (s *Session) queueNotice(ctx context.Context, message models.Message) (uint64, error) {
	if err := noticeError(message); err != nil {
		return 0, err
	}
	return s.accept(ctx, "Notice", newControl(message, MessageSourceNotice))
}
