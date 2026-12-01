package host

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/gotato"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/profile"
	"github.com/jinhuang712/gotato/record"
	"github.com/jinhuang712/gotato/store"
)

// The calls the core keeps for the host of its Sessions (decision 048). The core
// hands them over through internal/hostlink as untyped values; their types are
// asserted here, once, when the package is loaded, so a drift between the core
// and the host fails the first program that imports both and not a call in
// the middle of a Run.
var (
	withFeed         = hostlink.WithFeed.(func(*gotato.Feed) gotato.SessionOption)
	withRunStart     = hostlink.WithRunStart.(func(func(models.RunID)) gotato.SessionOption)
	withQueueHandoff = hostlink.WithQueueHandoff.(func() gotato.SessionOption)
	withRequestID    = hostlink.WithRequestID.(func(string) gotato.SessionOption)

	takeQueued = hostlink.TakeQueued.(func(*gotato.Session) []gotato.Queued)
	requeue    = hostlink.Requeue.(func(*gotato.Session, []gotato.Queued) []gotato.Queued)
	dropQueued = hostlink.DropQueued.(func(*gotato.Session, []gotato.Queued, string))

	feedLast        = hostlink.FeedLast.(func(*gotato.Feed) uint64)
	newFeed         = hostlink.NewFeed.(func(gotato.EventSource) *gotato.Feed)
	newInstanceFeed = hostlink.NewInstanceFeed.(func() *gotato.Feed)
	mirrorTo        = hostlink.MirrorTo.(func(*gotato.Feed, *gotato.Feed))
	setLabel        = hostlink.SetLabel.(func(*gotato.Feed, string))
	publish         = hostlink.Publish.(func(*gotato.Feed, gotato.Event))
	publishLabeled  = hostlink.PublishLabeled.(func(*gotato.Feed, gotato.Event, string))

	queueNotice          = hostlink.QueueNotice.(func(context.Context, *gotato.Session, models.Message) (uint64, error))
	subscribeVerify      = hostlink.SubscribeVerify.(func(func(context.Context) error) gotato.SubscribeOption)
	subscribeLabelFilter = hostlink.SubscribeLabelFilter.(func(func(gotato.Event, string) bool) gotato.SubscribeOption)
)

// The calls of a store Writer that only the host makes, handed over by
// package store through internal/hostlink in the same way and asserted here.
var (
	withGuard       = hostlink.WithGuard.(func(func() error) store.WriterOption)
	withHolderCheck = hostlink.WithHolderCheck.(func(func(context.Context, record.Claim, bool) error) store.WriterOption)
	withPublisher   = hostlink.WithPublisher.(func(func(gotato.Event)) store.WriterOption)
	withWaited      = hostlink.WithWaited.(func() store.WriterOption)
	setPublisher    = hostlink.SetPublisher.(func(*store.Writer, func(gotato.Event)))
	resume          = hostlink.Resume.(func(context.Context, *store.Writer) error)
	writeTimeout    = hostlink.WriteTimeout.(time.Duration)
)

// The TaskSpec document calls of package profile that only the host makes,
// handed over through internal/hostlink in the same way and asserted here.
var (
	encodeTaskSpec = hostlink.EncodeTaskSpec.(func(profile.TaskSpec) ([]byte, error))
	decodeTaskSpec = hostlink.DecodeTaskSpec.(func(string, []byte) (profile.TaskSpec, error))
)

// The calls of package record that only the host makes, handed over through
// internal/hostlink in the same way and asserted here.
var (
	estimateTokens = hostlink.EstimateTokens.(func([]models.Message) int)
	reportOf       = hostlink.ReportOf.(func(gotato.ContextInspection) record.Report)
)

// newNotice is the core's notice Message, handed over through
// internal/hostlink in the same way and asserted here.
var newNotice = hostlink.NewNotice.(func(models.NoticeSource, string, string) models.Message)
