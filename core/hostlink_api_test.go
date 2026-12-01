package core_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// The host calls, as a test outside the core reaches them: through
// internal/hostlink, with the type of each asserted once, as package host does.
var (
	withFeed         = hostlink.WithFeed.(func(*core.Feed) core.SessionOption)
	withRunStart     = hostlink.WithRunStart.(func(func(models.RunID)) core.SessionOption)
	withQueueHandoff = hostlink.WithQueueHandoff.(func() core.SessionOption)
	withRequestID    = hostlink.WithRequestID.(func(string) core.SessionOption)
	requeue          = hostlink.Requeue.(func(*core.Session, []core.Queued) []core.Queued)
	newFeed          = hostlink.NewFeed.(func(core.EventSource) *core.Feed)
	newInstanceFeed  = hostlink.NewInstanceFeed.(func() *core.Feed)
	publish          = hostlink.Publish.(func(*core.Feed, core.Event))
	withNumber       = hostlink.WithNumber.(func(core.Event, uint64) core.Event)
)

// Every host call is set by the core's init, so a program that imports the
// core finds it there: none is nil, and none is exported by the core itself.
func TestEveryHostCallIsSetByTheCore(t *testing.T) {
	for name, call := range map[string]any{
		"WithFeed": hostlink.WithFeed, "WithRunStart": hostlink.WithRunStart, "WithQueueHandoff": hostlink.WithQueueHandoff,
		"WithRequestID": hostlink.WithRequestID, "TakeQueued": hostlink.TakeQueued, "Requeue": hostlink.Requeue,
		"DropQueued": hostlink.DropQueued, "Published": hostlink.Published, "FeedLast": hostlink.FeedLast,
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
