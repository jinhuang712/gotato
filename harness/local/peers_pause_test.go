package local_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// shown is the Session as c shows it, alone and in the list, which must agree.
func shown(t *testing.T, c *client.Client, session string) contract.SessionInfo {
	t.Helper()
	info, err := c.Session(context.Background(), session)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	sessions, err := c.Sessions(context.Background())
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	for _, listed := range sessions {
		if listed.ID == session && listed.Running == info.Running && listed.Pause == info.Pause {
			return info
		}
	}
	return contract.SessionInfo{}
}

// A Client of one Daemon pauses a Run of the other, sees how far the pause is
// and is told as that changes, and resumes the same Run.
func TestAClientPausesARunOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	reply := make(chan struct{})
	older := testkit.NewFuncModel(func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
		if len(testkit.ToolResults(request)) > 0 {
			return testkit.Text("done"), nil
		}
		select {
		case <-reply:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return testkit.ToolCalls(call(t, "call-1", contract.ToolBash, contract.BashArgs{Command: "true"})), nil
	})
	first, second, workspace := sideBySide(t, older, testkit.NewFakeModel(testkit.Text("unused")))
	session, err := first.client.NewSession(ctx, contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	watched := follow(t, second.client, session.ID)
	if err := first.client.Prompt(ctx, session.ID, contract.Prompt{Text: "hello"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	testkit.Eventually(t, "the model call", func() bool { return len(older.Requests()) == 1 })
	if info := shown(t, second.client, session.ID); !info.Running || info.Pause != "" {
		t.Errorf("before the pause the other Daemon shows running %v, pause %q", info.Running, info.Pause)
	}
	if err := second.client.Pause(ctx, session.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if info := shown(t, second.client, session.ID); !info.Running || info.Pause != contract.PausePausing {
		t.Errorf("with the model call in flight the other Daemon shows running %v, pause %q", info.Running, info.Pause)
	}
	notices, err := second.client.Notices(ctx)
	if err != nil {
		t.Fatalf("Notices: %v", err)
	}
	t.Cleanup(func() { _ = notices.Close() })
	close(reply)
	patience, cancel := context.WithTimeout(ctx, testkit.HangLimit)
	defer cancel()
	for shown(t, second.client, session.ID).Pause != contract.PausePaused {
		if _, err := notices.Next(patience); err != nil {
			t.Fatalf("no notice of the pause: %v", err)
		}
	}
	if calls := len(older.Requests()); calls != 1 || len(watched.ends()) != 0 {
		t.Errorf("%d model calls and the ends %v of a paused Run", calls, watched.ends())
	}

	if err := second.client.Resume(ctx, session.ID); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	testkit.Eventually(t, "the Run to end", func() bool { return len(watched.ends()) == 1 })
	if ends, starts := watched.ends(), watched.starts(); ends[0] != core.RunStatusCompleted || starts != 1 {
		t.Errorf("%d Runs started and ended %v, want the one completed", starts, ends)
	}
	for name, c := range map[string]*client.Client{"first": first.client, "second": second.client} {
		testkit.Eventually(t, "the "+name+" Daemon to show it idle", func() bool {
			info := shown(t, c, session.ID)
			return info.ID != "" && !info.Running && info.Pause == ""
		})
	}
}

// splitDesk is two Daemons with a Session, the root, whose helper is at work in
// the first. The root is idle, and "go on" starts its next Run in either.
type splitDesk struct {
	t             *testing.T
	first, second *served
	root, helper  string
	older, newer  *testkit.FuncModel
	// shows is the Daemon that show asks, the second while it lives.
	shows *served
	// helped and rooted let the model calls of the helper and of the root's next
	// Run go on, to a tool call and then to the end.
	helped, rooted chan struct{}
}

func newSplitDesk(t *testing.T) *splitDesk {
	t.Helper()
	d := &splitDesk{t: t, helped: make(chan struct{}), rooted: make(chan struct{})}
	reply := func(ctx context.Context, request models.ModelRequest) (testkit.Script, error) {
		last := request.Messages[len(request.Messages)-1]
		if last.ToolResult != nil {
			return testkit.Text("done"), nil
		}
		var asked string
		for _, message := range slices.Backward(request.Messages) {
			if message.Role == models.RoleUser {
				asked = models.TextOf(message)
				break
			}
		}
		var gate chan struct{}
		switch {
		case strings.HasSuffix(asked, "hand it over"):
			return testkit.ToolCalls(call(t, "spawn", contract.ToolSpawn, contract.SpawnArgs{Prompt: "dig deep", Mode: contract.SpawnModeNotify})), nil
		case strings.HasSuffix(asked, "dig deep"):
			gate = d.helped
		case strings.HasSuffix(asked, "go on"):
			gate = d.rooted
		default:
			return testkit.Text("noted"), nil
		}
		select {
		case <-gate:
			return testkit.ToolCalls(call(t, "look", contract.ToolBash, contract.BashArgs{Command: "true"})), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	d.older, d.newer = testkit.NewFuncModel(reply), testkit.NewFuncModel(reply)
	var workspace string
	d.first, d.second, workspace = sideBySide(t, d.older, d.newer)
	root, err := d.first.client.NewSession(t.Context(), contract.NewSession{Workspace: workspace})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	d.root, d.shows = root.ID, d.second
	if err := d.first.client.Prompt(t.Context(), d.root, contract.Prompt{Text: "hand it over"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	testkit.Eventually(t, "the root to hand its work over and end", func() bool {
		return d.show(d.root).Last != nil && !d.show(d.root).Running
	})
	helpers, err := d.second.client.Helpers(t.Context(), d.root)
	if err != nil || len(helpers) != 1 {
		t.Fatalf("Helpers = %+v, %v, want the one", helpers, err)
	}
	d.helper = helpers[0].ID
	// The two requests of the root, and the one of the helper.
	testkit.Eventually(t, "the helper's model call", func() bool { return len(d.older.Requests()) == 3 })
	return d
}

// show is the Session as shows has it.
func (d *splitDesk) show(session string) contract.SessionInfo {
	d.t.Helper()
	info, err := d.shows.client.Session(d.t.Context(), session)
	if err != nil {
		d.t.Fatalf("Session: %v", err)
	}
	return info
}

// parks waits until each of sessions is shown as paused.
func (d *splitDesk) parks(sessions ...string) {
	d.t.Helper()
	for _, session := range sessions {
		testkit.Eventually(d.t, "the Run to wait", func() bool { return d.show(session).Pause == contract.PausePaused })
	}
}

// completes waits until the Run of the Session has completed.
func (d *splitDesk) completes(session string) {
	d.t.Helper()
	testkit.Eventually(d.t, "the Run to complete", func() bool {
		info := d.show(session)
		return info.Pause == "" && info.Last != nil && info.Last.Status == string(core.RunStatusCompleted)
	})
}

func (d *splitDesk) pause() {
	d.t.Helper()
	if err := d.second.client.Pause(d.t.Context(), d.root); err != nil {
		d.t.Fatalf("Pause: %v", err)
	}
}

func (d *splitDesk) resume() {
	d.t.Helper()
	if err := d.second.client.Resume(d.t.Context(), d.root); err != nil {
		d.t.Fatalf("Resume: %v", err)
	}
}

// A pause of an idle Session reaches its helper in the other Daemon.
func TestAPauseOfAnIdleSessionReachesItsHelperInAnotherDaemon(t *testing.T) {
	t.Parallel()
	d := newSplitDesk(t)
	d.pause()
	if info := d.show(d.helper); info.Pause != contract.PausePausing {
		t.Errorf("the helper is shown with pause %q, want it pausing", info.Pause)
	}
	close(d.helped)
	d.parks(d.helper)
	if info := d.show(d.root); info.Running || info.Pause != "" {
		t.Errorf("the idle root is shown running %v with pause %q", info.Running, info.Pause)
	}
	d.resume()
	d.completes(d.helper)
}

// An idle helper that is woken in one Daemon while its root is paused in the other
// calls no model until the pause is over, whichever Daemon is asked to end it.
func TestAHelperWokenInAnotherDaemonWaitsForThePause(t *testing.T) {
	t.Parallel()
	resumed := func(by func(*splitDesk) *served) func(*splitDesk) error {
		return func(d *splitDesk) error { return by(d).client.Resume(d.t.Context(), d.root) }
	}
	for name, end := range map[string]func(d *splitDesk) error{
		"resumed where the root runs":    resumed(func(d *splitDesk) *served { return d.second }),
		"resumed where the helper waits": resumed(func(d *splitDesk) *served { return d.first }),
		"the root is stopped":            func(d *splitDesk) error { return d.second.client.Abort(d.t.Context(), d.root) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newSplitDesk(t)
			close(d.helped)
			d.completes(d.helper)
			// The root answers the report of the helper in the first Daemon.
			testkit.Eventually(t, "the root to hear of it", func() bool { return len(d.older.Requests()) == 5 && !d.show(d.root).Running })
			if err := d.second.client.Prompt(t.Context(), d.root, contract.Prompt{Text: "go on"}); err != nil {
				t.Fatalf("Prompt: %v", err)
			}
			testkit.Eventually(t, "the root's model call", func() bool { return len(d.newer.Requests()) == 1 })
			d.pause()
			close(d.rooted)
			d.parks(d.root)
			d.shows = d.first
			d.parks(d.root)

			if _, err := d.first.client.Send(t.Context(), d.helper, contract.Message{Text: "one more"}); err != nil {
				t.Fatalf("Send: %v", err)
			}
			d.parks(d.helper)
			if calls := len(d.older.Requests()); calls != 5 {
				t.Errorf("%d model calls of the helper under the pause", calls-5)
			}
			if err := end(d); err != nil {
				t.Fatalf("end the pause: %v", err)
			}
			testkit.Eventually(t, "the helper's model call", func() bool { return len(d.older.Requests()) == 6 })
			d.completes(d.helper)
		})
	}
}

// A Session at work in one Daemon and its helper in the other are paused and
// resumed as one. The helper is let go too when the Session ends while it is
// paused, since nobody would think of resuming it then.
func TestAPauseHoldsASessionAndItsHelperInTwoDaemons(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(d *splitDesk){
		"resumed": func(d *splitDesk) { d.resume(); d.completes(d.root) },
		"stopped": func(d *splitDesk) {
			if err := d.second.client.Abort(d.t.Context(), d.root); err != nil {
				d.t.Fatalf("Abort: %v", err)
			}
		},
		"closed with its Daemon": func(d *splitDesk) { d.shows = d.first; d.second.close() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newSplitDesk(t)
			if err := d.second.client.Prompt(t.Context(), d.root, contract.Prompt{Text: "go on"}); err != nil {
				t.Fatalf("Prompt: %v", err)
			}
			testkit.Eventually(t, "the root's model call", func() bool { return len(d.newer.Requests()) == 1 })
			d.pause()
			close(d.helped)
			close(d.rooted)
			d.parks(d.root, d.helper)
			if older, newer := len(d.older.Requests()), len(d.newer.Requests()); older != 3 || newer != 1 {
				t.Errorf("%d and %d model calls under the pause, want none more than 3 and 1", older, newer)
			}
			end(d)
			d.completes(d.helper)
		})
	}
}
