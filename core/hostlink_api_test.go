package core_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// The host calls, as a test outside the core reaches them: through
// internal/hostlink, with the type of each asserted once, as package host does.
var (
	withFeed          = hostlink.WithFeed.(func(*core.Feed) core.SessionOption)
	withRunStart      = hostlink.WithRunStart.(func(func(models.RunID)) core.SessionOption)
	withQueueHandoff  = hostlink.WithQueueHandoff.(func() core.SessionOption)
	withRequestID     = hostlink.WithRequestID.(func(string) core.SessionOption)
	withDeferToolSets = hostlink.WithDeferToolSets.(func() core.SessionOption)
	requeue           = hostlink.Requeue.(func(*core.Session, []core.Queued) []core.Queued)
	promptQueued      = hostlink.PromptQueued.(func(context.Context, *core.Session, core.Queued) (core.RunResult, error))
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
		"WithFeed": hostlink.WithFeed, "WithRunStart": hostlink.WithRunStart, "WithQueueHandoff": hostlink.WithQueueHandoff,
		"WithRequestID": hostlink.WithRequestID, "WithDeferToolSets": hostlink.WithDeferToolSets,
		"TakeQueued": hostlink.TakeQueued, "TakePause": hostlink.TakePause, "SeedPause": hostlink.SeedPause, "Requeue": hostlink.Requeue,
		"DropQueued": hostlink.DropQueued, "Withdraw": hostlink.Withdraw, "PromptQueued": hostlink.PromptQueued, "Published": hostlink.Published, "FeedLast": hostlink.FeedLast,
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

// A Run a host starts with a queued message commits it with the source it was
// queued under, an Interrupt as a Steer, and a Prompt stays a prompt.
func TestPromptQueuedCommitsTheQueuedSource(t *testing.T) {
	t.Parallel()
	s, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}))
	if err != nil {
		t.Fatal(err)
	}
	seen := testkit.RecordEvents(s)
	if _, err := s.Prompt(context.Background(), models.UserMessage("p")); err != nil {
		t.Fatal(err)
	}
	for _, source := range []core.MessageSource{core.MessageSourceSteer, core.MessageSourceFollowUp, core.MessageSourceInterrupt} {
		if _, err := promptQueued(context.Background(), s, core.Queued{Message: models.UserMessage(string(source)), Source: source}); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]core.MessageSource{}
	for _, event := range seen.OfKind(core.EventKindMessageCommitted) {
		if e, ok := event.(core.MessageCommitted); ok && e.Message.Role == models.RoleUser {
			got[models.TextOf(e.Message)] = e.Source
		}
	}
	want := map[string]core.MessageSource{"p": core.MessageSourcePrompt, "steer": core.MessageSourceSteer, "follow_up": core.MessageSourceFollowUp, "interrupt": core.MessageSourceSteer}
	for text, source := range want {
		if got[text] != source {
			t.Errorf("%q was committed as %q, want %q", text, got[text], source)
		}
	}
}
