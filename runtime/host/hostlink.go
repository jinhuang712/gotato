package host

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// hostInbox is what waits for the Runs of one admission: the messages, and the
// keys that pause a Run. It is an alias because the core, whose inbox it is,
// names the type too (core.hostInbox says what each method does).
type hostInbox = interface {
	Paused() bool
	Resume(runID models.RunID, key string) (core.PauseState, bool)
	Empty() []core.Queued
	Waiting() []models.MessageID
	Keep(ids []models.MessageID) []core.Queued
}

// The calls the core keeps for the host of its Sessions (decision 048). The core
// hands them over through internal/hostlink as untyped values; their types are
// asserted here, once, when the package is loaded, so a drift between the core
// and the host fails the first program that imports both and not a call in
// the middle of a Run.
var (
	withFeed          = hostlink.WithFeed.(func(*core.Feed) core.SessionOption)
	withRunStart      = hostlink.WithRunStart.(func(func(models.RunID)) core.SessionOption)
	withInbox         = hostlink.WithInbox.(func(hostInbox) core.SessionOption)
	withRequestID     = hostlink.WithRequestID.(func(string) core.SessionOption)
	withDeferToolSets = hostlink.WithDeferToolSets.(func() core.SessionOption)

	newInbox    = hostlink.NewInbox.(func() hostInbox)
	fillInbox   = hostlink.FillInbox.(func(*core.Session, []core.PendingNotice))
	settleInbox = hostlink.SettleInbox.(func(*core.Session, core.DropWhy) bool)
	runNext     = hostlink.RunNext.(func(context.Context, *core.Session) (core.RunResult, error))
	sendMessage = hostlink.Send.(func(context.Context, *core.Session, models.Message, core.MessageSource, string) error)
	withdraw    = hostlink.Withdraw.(func(*core.Session, models.MessageID) (models.Message, error))
	writeEvents = hostlink.WriteEvents.(func(context.Context, *core.Session, []core.Event) ([]core.Event, error))
	statusOf    = hostlink.StatusOf.(func(models.ErrorCode) core.RunStatus)
	maxNotices  = hostlink.MaxNotices.(func(core.Limits) int)

	feedLast        = hostlink.FeedLast.(func(*core.Feed) uint64)
	newFeed         = hostlink.NewFeed.(func(core.EventSource) *core.Feed)
	newInstanceFeed = hostlink.NewInstanceFeed.(func() *core.Feed)
	mirrorTo        = hostlink.MirrorTo.(func(*core.Feed, *core.Feed))
	setLabel        = hostlink.SetLabel.(func(*core.Feed, string))
	publish         = hostlink.Publish.(func(*core.Feed, core.Event))
	publishLabeled  = hostlink.PublishLabeled.(func(*core.Feed, core.Event, string))

	requestFor           = hostlink.RequestFor.(func(*core.Session, context.Context, []models.Message) (models.ModelRequest, error))
	queueNotice          = hostlink.QueueNotice.(func(context.Context, *core.Session, models.Message) (uint64, error))
	subscribeVerify      = hostlink.SubscribeVerify.(func(func(context.Context) error) core.SubscribeOption)
	subscribeLabelFilter = hostlink.SubscribeLabelFilter.(func(func(core.Event, string) bool) core.SubscribeOption)
)

// The calls of a store Writer that only the host makes, handed over by
// package store through internal/hostlink in the same way and asserted here.
var (
	withGuard       = hostlink.WithGuard.(func(func() error) store.WriterOption)
	withPublisher   = hostlink.WithPublisher.(func(func(core.Event)) store.WriterOption)
	loadWriter      = hostlink.LoadWriter.(func(context.Context, store.Records, string, string, ...store.WriterOption) (*store.Writer, error))
	claimWhyOf      = hostlink.ClaimWhyOf.(func(*record.Record) core.ClaimWhy)
	claimWriter     = hostlink.Claim.(func(*store.Writer, context.Context, core.ClaimWhy, func(core.Event)) error)
	claimIdleWriter = hostlink.ClaimIdle.(func(*store.Writer, context.Context, core.ClaimWhy, func(core.Event)) error)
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
	reportOf       = hostlink.ReportOf.(func(core.ContextInspection) record.Report)
	entriesBefore  = hostlink.EntriesBefore.(func([]record.Entry, models.MessageID) ([]record.Entry, error))
	entriesAt      = hostlink.EntriesAt.(func([]record.Entry, uint64) ([]record.Entry, error))
	viewRecord     = hostlink.ViewRecord.(func([]record.Entry) (*record.Record, error))
	cloneRecord    = hostlink.Clone.(func([]record.Entry, string, []string) (*record.Record, error))
	cloneRecordAt  = hostlink.CloneAt.(func([]record.Entry, string, []string) (*record.Record, error))
	stillWaiting   = hostlink.StillWaiting.(func(*record.Record, []models.MessageID) []models.MessageID)
	rewindRecord   = hostlink.Rewind.(func(*record.Record, []record.Entry, hostlink.RewindPoint, []string) (core.SessionRewound, error))
)

// The calls of package compaction that only the host makes, handed over in the
// same way.
var (
	describeCompaction = hostlink.DescribeCompaction.(func(*compaction.AutoCompactor, *record.Report, models.ModelRequest))
	sameRecord         = hostlink.SameRecord.(func(context.Context, compaction.EntryLog, string, string) (bool, error))
)

// newNotice is the core's notice Message, handed over through
// internal/hostlink in the same way and asserted here.
var newNotice = hostlink.NewNotice.(func(models.NoticeSource, string, []models.ContentPart) models.Message)
