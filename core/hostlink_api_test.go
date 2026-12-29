package core_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// hostInbox is the type of an inbox, as package host names it.
type hostInbox = interface {
	Paused() bool
	Resume(runID models.RunID, key string) (core.PauseState, bool)
	Empty() []core.Queued
	Waiting() []models.MessageID
	Keep(ids []models.MessageID) []core.Queued
}

// The host calls, as a test outside the core reaches them: through
// internal/hostlink, with the type of each asserted once, as package host does.
var (
	withFeed          = hostlink.WithFeed.(func(*core.Feed) core.SessionOption)
	withRunStart      = hostlink.WithRunStart.(func(func(models.RunID)) core.SessionOption)
	withInbox         = hostlink.WithInbox.(func(hostInbox) core.SessionOption)
	newInbox          = hostlink.NewInbox.(func() hostInbox)
	withRequestID     = hostlink.WithRequestID.(func(string) core.SessionOption)
	withDeferToolSets = hostlink.WithDeferToolSets.(func() core.SessionOption)
	newFeed           = hostlink.NewFeed.(func(core.EventSource) *core.Feed)
	newInstanceFeed   = hostlink.NewInstanceFeed.(func() *core.Feed)
	publish           = hostlink.Publish.(func(*core.Feed, core.Event))
	withNumber        = hostlink.WithNumber.(func(core.Event, uint64) core.Event)
)

// Every host call is set by the core's init, so a program that imports the
// core finds it there: none is nil, and none is exported by the core itself.
func TestEveryHostCallIsSetByTheCore(t *testing.T) {
	t.Parallel()
	for name, call := range map[string]any{
		"WithFeed": hostlink.WithFeed, "WithRunStart": hostlink.WithRunStart, "NewInbox": hostlink.NewInbox, "WithInbox": hostlink.WithInbox,
		"WithRequestID": hostlink.WithRequestID, "WithDeferToolSets": hostlink.WithDeferToolSets,
		"FillInbox": hostlink.FillInbox, "RunNext": hostlink.RunNext, "SettleInbox": hostlink.SettleInbox,
		"Send": hostlink.Send, "Withdraw": hostlink.Withdraw, "Published": hostlink.Published, "FeedLast": hostlink.FeedLast,
		"NewFeed": hostlink.NewFeed, "NewInstanceFeed": hostlink.NewInstanceFeed, "MirrorTo": hostlink.MirrorTo,
		"SetLabel": hostlink.SetLabel, "Publish": hostlink.Publish, "PublishLabeled": hostlink.PublishLabeled,
		"QueueNotice": hostlink.QueueNotice, "SubscribeVerify": hostlink.SubscribeVerify, "SubscribeLabelFilter": hostlink.SubscribeLabelFilter,
		"WithNumber": hostlink.WithNumber, "WithSession": hostlink.WithSession, "WithoutBody": hostlink.WithoutBody,
	} {
		if call == nil {
			t.Errorf("hostlink.%s is nil: the core did not set it", name)
		}
	}
}
