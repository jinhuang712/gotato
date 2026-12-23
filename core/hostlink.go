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
// and store assert their types once.
func init() {
	// The options that tie a Session to its host.
	hostlink.WithFeed = withFeed
	hostlink.WithRunStart = withRunStart
	hostlink.WithQueueHandoff = withQueueHandoff
	hostlink.WithRequestID = withRequestID
	hostlink.WithDeferToolSets = withDeferToolSets

	// What a Run leaves, the messages and the pause.
	hostlink.TakeQueued = (*Session).takeQueued
	hostlink.TakePause = (*Session).takePause
	hostlink.SeedPause = (*Session).seedPause
	hostlink.Requeue = (*Session).requeue
	hostlink.DropQueued = (*Session).dropQueued
	hostlink.PromptQueued = func(ctx context.Context, s *Session, queued Queued) (RunResult, error) {
		return s.promptQueued(ctx, queued)
	}

	// What a host asks of a live Session.
	hostlink.Withdraw = (*Session).withdraw
	hostlink.QueueNotice = func(ctx context.Context, s *Session, message models.Message) (uint64, error) {
		return s.queueNotice(ctx, message)
	}
	hostlink.WriteEvents = func(ctx context.Context, s *Session, events []Event) ([]Event, error) {
		written, failure := s.writeEvents(ctx, events)
		return written, asError(failure)
	}
	hostlink.Published = (*Session).published
	hostlink.StatusOf = statusOf
	hostlink.MaxNotices = func(limits Limits) int { return int(limits.withDefaults().MaxNotices) }
	hostlink.SettleGrace = settleGrace

	// The Feeds of a host and the options of its streams.
	hostlink.NewFeed = newFeed
	hostlink.NewInstanceFeed = newInstanceFeed
	hostlink.FeedLast = (*Feed).lastNumber
	hostlink.MirrorTo = (*Feed).mirrorTo
	hostlink.SetLabel = (*Feed).setLabel
	hostlink.Publish = (*Feed).publish
	hostlink.PublishLabeled = (*Feed).publishLabeled
	hostlink.SubscribeVerify = subscribeVerify
	hostlink.SubscribeLabelFilter = subscribeLabelFilter

	// The edits of a stored Event that the Record and its writer make.
	hostlink.WithNumber = withNumber
	hostlink.WithSession = withSession
	hostlink.WithoutBody = withoutBody

	// How a request is laid out and measured, and how a notice is made, for the
	// inspection of a Record and the host's own notices.
	hostlink.AssembleRequest = assembleRequest
	hostlink.EstimateContext = estimateContext
	hostlink.MessagesBytes = messagesBytes
	hostlink.RequestBytes = requestBytes
	hostlink.NewNotice = newNotice
	hostlink.CutOffNotice = cutOffNotice
}
