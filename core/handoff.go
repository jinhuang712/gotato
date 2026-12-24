package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// Queued is a message that waited in a queue when a Run ended.
type Queued struct {
	Message models.Message
	Source  MessageSource
	number  uint64
}

// queuedNotice returns the queue entry of a notice that was reported queued
// already, as number, the notice_queued Event that said so. A host that keeps a
// notice between Runs gives it to the next Session with fillInbox.
func queuedNotice(message models.Message, number uint64) Queued {
	return Queued{Message: message, Source: MessageSourceNotice, number: number}
}

// fillInbox readies the host's inbox for the Run the Session is made for, with
// the notices that wait in the Record. All of it was reported queued already, so
// only what the limits of the Session leave no room for has an Event: its drop.
func (s *Session) fillInbox(kept []PendingNotice) {
	notices := make([]control, len(kept))
	for i, notice := range kept {
		queued := notice.Queued()
		notices[i] = newControl(queued.Message, queued.Source)
		notices[i].number = queued.number
	}
	for _, c := range s.inbox.refill(notices) {
		s.drop(c, DropWhyQueueFull)
	}
}

// runNext is Prompt for the first message that a settled Run left in the host's
// inbox, committed with the source it was queued under.
// [DATA-LOSS] a message reported queued must end committed or dropped: a Run that began sees to the one it starts with (dropPrompt), and one that never began does not.
func (s *Session) runNext(ctx context.Context) (RunResult, error) {
	next := s.inbox.takeNext()
	result, err := s.runPrompt(ctx, next)
	if result.RunID == "" && models.NotRun(err) {
		s.drop(next, DropWhyRunFailed)
	}
	return result, err
}

// settleInbox gives the inbox back to the host once the Session's Run is over,
// and reports whether it holds messages for a Run that follows. They are dropped
// instead when why says a reason. A notice asks for no work, so none starts a
// Run: one from a service waits in the Record for the next, and Gotato's own,
// such as time_away, mattered only at the time.
func (s *Session) settleInbox(why DropWhy) (follows bool) {
	s.seal()
	if why != "" {
		for _, c := range s.inbox.drain(isMessage) {
			s.drop(c, why)
		}
	}
	for _, c := range s.inbox.drain(isNotice) {
		if c.message.Notice.Source == models.NoticeSourceGotato {
			s.drop(c, DropWhyRunEnded)
		}
	}
	return s.inbox.settle()
}
