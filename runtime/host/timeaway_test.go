package host_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// timeAwayRunner is an Instance whose clock the test moves, over an echo model
// that remembers its requests.
func timeAwayRunner(t *testing.T, clock *fakeClock, agent profile.AgentProfile, awayAfter time.Duration) (*host.Runner, *testkit.FakeModel) {
	t.Helper()
	scripts := make([]testkit.Script, 8)
	for i := range scripts {
		scripts[i] = testkit.Text("ok")
	}
	model := testkit.NewFakeModel(scripts...)
	agent.Name, agent.Model = "echo", model
	runner, err := host.New(host.WithClock(host.Config{
		Store: testkit.MemStore(), Instance: "a", Heartbeat: host.Heartbeat{TTL: 4000 * time.Hour},
		Bounds: host.Bounds{Queue: host.QueuePolicyWait}, Profiles: registry(t, agent), DefaultAgent: agent.Name,
		TimeAwayAfter: awayAfter, Warm: host.WarmPolicy{NoIdleCompaction: true},
	}, clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner, model
}

func lastRequestTexts(model *testkit.FakeModel) []string {
	request, _ := model.LastRequest()
	return texts(request.Messages)
}

// A message that starts a Run after the Session was idle longer than the
// threshold is followed by a time_away notice with how long it has been and the
// time now; inside the threshold there is none. The idle time is read from the
// Record, so a Session that left memory gets the notice the same.
func TestATimeAwayNoticeFollowsAMessageAfterALongAbsence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// The Record's times are the system's; the Runner's clock starts there.
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	runner, model := timeAwayRunner(t, clock, profile.AgentProfile{}, 0)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	runOn(t, runner, s.ID, "first")
	if got := lastRequestTexts(model); !equal(got, []string{"user:first"}) {
		t.Fatalf("the first Run got %v", got)
	}

	// Inside the threshold: none. The Session is still warm.
	clock.Advance(29 * time.Minute)
	runOn(t, runner, s.ID, "soon")
	if got := lastRequestTexts(model); got[len(got)-1] != "user:soon" {
		t.Fatalf("a message inside the threshold got %v", got)
	}

	// Past it: 3 days. The warm copy left at its TTL; the Record tells.
	clock.Advance(72 * time.Hour)
	if runner.WarmSessions() != 0 {
		t.Fatalf("%d warm Sessions after 3 days", runner.WarmSessions())
	}
	runOn(t, runner, s.ID, "back")
	got := lastRequestTexts(model)
	now := clock.Now().UTC().Format(time.RFC3339)
	want := noticeText(core.NoticeTimeAway, "It has been 3 days since the last message. It is now "+now+".")
	if len(got) < 2 || got[len(got)-2] != "user:back" || got[len(got)-1] != want {
		t.Fatalf("a message after 3 days got %v, want it followed by %s", got, want)
	}

	// The notice is kept in the Record, as Gotato's own, with its Events.
	rcd, _ := runner.Record(ctx, s.ID)
	messages := rcd.Messages
	last := messages[len(messages)-2]
	if last.Role != models.RoleNotice || last.Notice.Kind != core.NoticeTimeAway || last.Notice.Source != models.NoticeSourceGotato {
		t.Fatalf("the Record keeps %+v", last)
	}
}

func TestTimeAwayThresholdIsPerAgentAndCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		threshold time.Duration
		gap       time.Duration
		want      string
	}{
		{"a short threshold fires", 10 * time.Minute, 11*time.Minute + 30*time.Second, "It has been 11 minutes since the last message."},
		{"an hour reads as one hour", time.Minute, time.Hour + 30*time.Second, "It has been 1 hour since the last message."},
		{"the default is 30 minutes", 0, 31*time.Minute + 30*time.Second, "It has been 31 minutes since the last message."},
		{"off", -1, 1000 * time.Hour, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
			runner, model := timeAwayRunner(t, clock, profile.AgentProfile{}, tc.threshold)
			s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
			runOn(t, runner, s.ID, "first")
			clock.Advance(tc.gap)
			runOn(t, runner, s.ID, "second")
			got := lastRequestTexts(model)
			last := got[len(got)-1]
			if tc.want == "" {
				if last != "user:second" {
					t.Fatalf("got %v, want no notice", got)
				}
				return
			}
			if !strings.Contains(last, tc.want) {
				t.Fatalf("got %v, want a notice with %q", got, tc.want)
			}
		})
	}
}

// The time is shown in the zone the Agent sets for its Segments' times.
func TestTimeAwayShowsTheTimeInTheAgentsZone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	zone := time.FixedZone("UTC+8", 8*3600)
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	agent := profile.AgentProfile{}
	agent.Compact.Location = zone
	runner, model := timeAwayRunner(t, clock, agent, 0)
	s, _ := runner.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	runOn(t, runner, s.ID, "first")
	clock.Advance(2 * time.Hour)
	runOn(t, runner, s.ID, "second")
	got := lastRequestTexts(model)
	if want := "It is now " + clock.Now().In(zone).Format(time.RFC3339) + "."; !strings.Contains(got[len(got)-1], want) || !strings.Contains(got[len(got)-1], "+08:00") {
		t.Fatalf("got %v, want %q", got, want)
	}
}

// Only a service's notice is durable. A Run that queued a time_away and died
// before it ended leaves no pending notice behind: the next Run works out its
// own, afresh, from the last Run that did end.
func TestATimeAwayOfACrashedRunIsNotKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := testkit.MemStore()
	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	first := timeAwayInstance(t, st, "first", clock)
	s, _ := first.CreateSession(ctx, host.CreateSessionRequest{Agent: "echo"})
	runOn(t, first, s.ID, "hello")
	if err := first.Close(ctx); err != nil {
		t.Fatal(err)
	}

	// A writer that queued a time_away and died: no run_ended, no release.
	dead, err := store.OpenWriter(ctx, st.Records, s.ID, "dead")
	if err != nil {
		t.Fatal(err)
	}
	stale := core.NoticeQueued{
		Header: core.NewHeader(models.SessionID(s.ID), "", 0), MessageID: "stale", NoticeKind: core.NoticeTimeAway,
		Source: models.NoticeSourceGotato, Text: "It has been 40 minutes since the last message. It is now stale.",
	}
	if _, err := dead.Write(ctx, []core.Event{stale}); err != nil {
		t.Fatal(err)
	}

	clock.Advance(73 * time.Hour)
	second := timeAwayInstance(t, st, "second", clock)
	runOn(t, second, s.ID, "back")
	rcd, _ := second.Record(ctx, s.ID)
	count := 0
	for _, m := range rcd.Messages {
		if m.Role == models.RoleNotice && m.Notice.Kind == core.NoticeTimeAway {
			count++
			if !strings.Contains(models.TextOf(m), "3 days") || strings.Contains(models.TextOf(m), "stale") {
				t.Fatalf("the time_away = %q, want one worked out afresh", models.TextOf(m))
			}
		}
	}
	if count != 1 {
		t.Fatalf("%d time_away notices in the Record, want exactly 1", count)
	}
}

// timeAwayInstance is one of several Instances over st whose clock the test
// moves.
func timeAwayInstance(t *testing.T, st store.Store, name string, clock *fakeClock) *host.Runner {
	t.Helper()
	model := testkit.NewFakeModel(testkit.Text("ok"), testkit.Text("ok"), testkit.Text("ok"))
	runner, err := host.New(host.WithClock(host.Config{
		Store: st, Instance: name, Heartbeat: host.Heartbeat{TTL: 4000 * time.Hour},
		Bounds:   host.Bounds{Queue: host.QueuePolicyWait},
		Profiles: registry(t, profile.AgentProfile{Name: "echo", Model: model}), DefaultAgent: "echo", Warm: host.WarmPolicy{NoIdleCompaction: true},
	}, clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	return runner
}
