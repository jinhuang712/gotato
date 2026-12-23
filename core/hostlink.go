package core

import (
	"context"

	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The calls that only the host of a Session needs are not methods of the
// core's API: a library user who sees them could call them by mistake, and each
// is contract once exported. The core sets them as function values in
// internal/hostlink, which documents each, and package host, testkit, record
// and store assert their types once. They are handed over in groups, one init
// for each.

// The options that tie a Session to its host.
func init() {
	hostlink.WithFeed = withFeed
	hostlink.WithRunStart = withRunStart
	hostlink.WithQueueHandoff = withQueueHandoff
	hostlink.WithRequestID = withRequestID
	hostlink.WithDeferToolSets = withDeferToolSets
}

// What a Run leaves, the messages and the pause, and
// what a host asks of a live Session.
func init() {
	hostlink.TakeQueued = func(s *Session) []Queued { return s.takeQueued() }
	hostlink.TakePause = func(s *Session) heldKeys { return s.takePause() }
	hostlink.SeedPause = func(s *Session, keys heldKeys) { s.seedPause(keys) }
	hostlink.Requeue = func(s *Session, messages []Queued) []Queued { return s.requeue(messages) }
	hostlink.DropQueued = func(s *Session, messages []Queued, why DropWhy) { s.dropQueued(messages, why) }
	hostlink.Withdraw = func(s *Session, id models.MessageID) (models.Message, error) { return s.withdraw(id) }
	hostlink.PromptQueued = func(ctx context.Context, s *Session, queued Queued) (RunResult, error) {
		return s.promptQueued(ctx, queued)
	}
	hostlink.QueueNotice = func(ctx context.Context, s *Session, message models.Message) (uint64, error) {
		return s.queueNotice(ctx, message)
	}
	hostlink.WriteEvents = func(ctx context.Context, s *Session, events []Event) ([]Event, error) {
		written, err := s.writeEvents(ctx, events)
		if err != nil {
			return nil, err
		}
		return written, nil
	}
	hostlink.Published = func(s *Session) uint64 { return s.published() }
	hostlink.StatusOf = statusOf
}

// The Feeds of a host and the options of its streams.
func init() {
	hostlink.NewFeed = newFeed
	hostlink.NewInstanceFeed = newInstanceFeed
	hostlink.FeedLast = func(f *Feed) uint64 { return f.lastNumber() }
	hostlink.MirrorTo = func(f, other *Feed) { f.mirrorTo(other) }
	hostlink.SetLabel = func(f *Feed, label string) { f.setLabel(label) }
	hostlink.Publish = func(f *Feed, event Event) { f.publish(event) }
	hostlink.PublishLabeled = func(f *Feed, event Event, label string) { f.publishLabeled(event, label) }
	hostlink.SubscribeVerify = subscribeVerify
	hostlink.SubscribeLabelFilter = subscribeLabelFilter
}

// The edits of a stored Event that the Record and its
// writer make.
func init() {
	hostlink.WithNumber = withNumber
	hostlink.WithSession = withSession
	hostlink.WithoutBody = withoutBody
}

// How a request is laid out and measured, and how a
// notice is made, for the inspection of a Record and the host's own notices.
func init() {
	hostlink.AssembleRequest = assembleRequest
	hostlink.EstimateContext = estimateContext
	hostlink.MessagesBytes = messagesBytes
	hostlink.RequestBytes = requestBytes
	hostlink.NewNotice = newNotice
	hostlink.CutOffNotice = cutOffNotice
}
