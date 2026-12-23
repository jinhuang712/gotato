package core

import (
	"context"

	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// The calls that only the host of a Session needs are not methods of the
// core's API (decision 048): a library user who sees them could call them by
// mistake, and each is contract once exported. The core sets them as function
// values in internal/hostlink, and package host, testkit, record and store
// assert their types once. They are in seven groups: the options that tie a
// Session to its host (withFeed, withRunStart, withQueueHandoff,
// withRequestID, withDeferToolSets), the messages and the pause a Run leaves
// (takeQueued, requeue, dropQueued, promptQueued, takePause, seedPause), the Feeds (newFeed, newInstanceFeed, mirrorTo, setLabel, publish,
// publishLabeled) and the count of what a Session published (published), and
// of what a Feed was given (lastNumber), the host's own notices and streams
// (queueNotice, subscribeVerify, subscribeLabelFilter), the Session's Journal
// (writeEvents), the edits of a
// stored Event's Header and body that the Record and its writer make
// (withNumber, withSession, withoutBody), and the calls of a request's layout and
// of a notice that the inspection of a Record and the host's own notices make
// (assembleRequest, contextParts, messagesBytes, requestBytes,
// newNotice).
func init() {
	hostlink.WithFeed = withFeed
	hostlink.WithRunStart = withRunStart
	hostlink.WithQueueHandoff = withQueueHandoff
	hostlink.WithRequestID = withRequestID
	hostlink.WithDeferToolSets = withDeferToolSets

	hostlink.TakeQueued = func(s *Session) []Queued { return s.takeQueued() }
	hostlink.TakePause = func(s *Session) heldKeys { return s.takePause() }
	hostlink.SeedPause = func(s *Session, keys heldKeys) { s.seedPause(keys) }
	hostlink.Requeue = func(s *Session, messages []Queued) []Queued { return s.requeue(messages) }
	hostlink.DropQueued = func(s *Session, messages []Queued, why DropWhy) { s.dropQueued(messages, why) }
	hostlink.Withdraw = func(s *Session, id models.MessageID) (models.Message, error) { return s.withdraw(id) }
	hostlink.PromptQueued = func(ctx context.Context, s *Session, queued Queued) (RunResult, error) {
		return s.promptQueued(ctx, queued)
	}
	hostlink.WriteEvents = func(ctx context.Context, s *Session, events []Event) ([]Event, error) {
		written, err := s.writeEvents(ctx, events)
		if err != nil {
			return nil, err
		}
		return written, nil
	}
	hostlink.StatusOf = statusOf
	hostlink.Published = func(s *Session) uint64 { return s.published() }

	hostlink.FeedLast = func(f *Feed) uint64 { return f.lastNumber() }
	hostlink.NewFeed = newFeed
	hostlink.NewInstanceFeed = newInstanceFeed
	hostlink.MirrorTo = func(f, other *Feed) { f.mirrorTo(other) }
	hostlink.SetLabel = func(f *Feed, label string) { f.setLabel(label) }
	hostlink.Publish = func(f *Feed, event Event) { f.publish(event) }
	hostlink.PublishLabeled = func(f *Feed, event Event, label string) { f.publishLabeled(event, label) }

	hostlink.QueueNotice = func(ctx context.Context, s *Session, message models.Message) (uint64, error) {
		return s.queueNotice(ctx, message)
	}
	hostlink.SubscribeVerify = subscribeVerify
	hostlink.SubscribeLabelFilter = subscribeLabelFilter

	hostlink.WithNumber = withNumber
	hostlink.WithSession = withSession
	hostlink.WithoutBody = withoutBody

	hostlink.AssembleRequest = assembleRequest
	hostlink.EstimateContext = contextParts
	hostlink.MessagesBytes = messagesBytes
	hostlink.RequestBytes = requestBytes
	hostlink.NewNotice = newNotice
	hostlink.CutOffNotice = cutOffNotice
	hostlink.NoticeKind = text.IsTagName
}
