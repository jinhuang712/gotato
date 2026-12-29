package window

import (
	"context"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"

	"github.com/egoist/mygo/ui"
)

// tellingDaemon is a Daemon that answers every question, and tells its notices
// as the test says.
type tellingDaemon struct {
	*fakeDaemon

	// asked has a value for each time the window asks for the notices. The test
	// answers with an error in refuse, or with a channel in tell, whose end
	// drops the connection.
	asked  chan struct{}
	refuse chan error
	tell   chan chan struct{}
	// told says that the notices are told now, and unseen counts the lists read
	// while they are not.
	told   atomic.Bool
	unseen atomic.Int32
}

func (d *tellingDaemon) Sessions(ctx context.Context) ([]contract.SessionInfo, error) {
	if !d.told.Load() {
		d.unseen.Add(1)
	}
	return d.fakeDaemon.Sessions(ctx)
}

func (d *tellingDaemon) Notices(ctx context.Context, open func(), _ func(contract.Notice)) error {
	select {
	case d.asked <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-d.refuse:
		return err
	case over := <-d.tell:
		d.told.Store(true)
		defer d.told.Store(false)
		open()
		select {
		case <-over:
		case <-ctx.Done():
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// newTellingRig is a window on a tellingDaemon that lists one conversation.
func newTellingRig(t *testing.T) (*rig, *tellingDaemon) {
	t.Helper()
	fake := &fakeDaemon{keySet: true, events: make(chan core.Event, 1), cut: make(chan error), listed: []contract.SessionInfo{{ID: "s1", Title: "A task"}}}
	d := &tellingDaemon{fakeDaemon: fake, asked: make(chan struct{}), refuse: make(chan error), tell: make(chan chan struct{})}
	r := &rig{t: t, daemon: fake, posts: make(chan func(), 256)}
	r.app = New(Config{Backend: d, Post: func(fn func()) { r.posts <- fn }, Home: "/Users/sam"})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(r.app.View, rigWidth, rigHeight, ui.TesterOptions{})
	r.app.Start()
	return r, d
}

// opens has the Daemon tell its notices, and gives what drops the connection.
func (d *tellingDaemon) opens() (drop func()) {
	<-d.asked
	over := make(chan struct{})
	d.tell <- over
	return func() { close(over) }
}

// The window reads what it shows once it is told of changes, and never sooner:
// a change between the two would not show. Until then the connection is not up,
// whatever else the Daemon answers.
func TestTheWindowReadsOnceItIsTold(t *testing.T) {
	r, d := newTellingRig(t)
	<-d.asked
	d.refuse <- &client.Error{Code: contract.RuntimeCodeDraining, Message: "draining", NotRun: true}
	r.pump("the window says that it connects again", func() bool { return r.shows(lineReconnecting) })
	drop := d.opens()
	r.pump("the list", func() bool { return len(r.app.convs.sessions.Peek()) == 1 })
	if n := d.unseen.Load(); n != 0 {
		t.Errorf("the window read the list %d times while no change would be told", n)
	}
	if r.app.link.Peek() != linkUp || r.shows(lineReconnecting) {
		t.Errorf("the notices are told, and the window shows %q", r.tt.Texts())
	}
	drop()
	r.pump("the window says that it connects again", func() bool { return r.shows(lineReconnecting) })
}

// A conversation whose follow ended because no Daemon could be had is followed
// again once there is one, and until then the window says what is wrong once.
func TestAConversationComesBackWithItsDaemon(t *testing.T) {
	r, d := newTellingRig(t)
	drop := d.opens()
	r.pump("the list", func() bool { return len(r.app.convs.sessions.Peek()) == 1 })
	r.app.open("s1")
	cv := r.app.convs.byID["s1"]
	r.pump("the conversation is read", func() bool { return cv.read.Peek() })

	drop()
	r.daemon.cut <- errGone
	r.pump("the follow ends", func() bool { return cv.feed == nil })
	<-d.asked
	d.refuse <- errGone
	r.pump("the line of a failed start", func() bool { return r.shows(lineStartFailed) })
	if r.shows("could not be read") {
		t.Errorf("the window says twice what is wrong: %q", r.tt.Texts())
	}

	d.opens()
	r.pump("the conversation is followed again", func() bool { return cv.feed != nil && !cv.cut() })
	if r.shows(lineStartFailed) || r.shows(lineReconnecting) {
		t.Errorf("the Daemon is back, and the window shows %q", r.tt.Texts())
	}
}

// When the Daemon did not start as the window opened, the window shows the
// initial failure, falls back to lineFirstStartFailed if dismissed while still
// down, and recovers automatically once the Daemon answers.
func TestWindowRecoversWhenInitialDaemonStartFails(t *testing.T) {
	fake := &fakeDaemon{keySet: true, events: make(chan core.Event, 1), cut: make(chan error), listed: []contract.SessionInfo{{ID: "s1", Title: "Recovered"}}}
	d := &tellingDaemon{fakeDaemon: fake, asked: make(chan struct{}), refuse: make(chan error), tell: make(chan chan struct{})}
	r := &rig{t: t, daemon: fake, posts: make(chan func(), 256)}
	r.app = New(Config{
		Backend:      d,
		Post:         func(fn func()) { r.posts <- fn },
		Home:         "/Users/sam",
		StartProblem: "The Daemon did not start: exit status 1",
	})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(r.app.View, rigWidth, rigHeight, ui.TesterOptions{})
	r.app.Start()

	<-d.asked
	d.refuse <- errGone
	r.pump("initial start failed link state", func() bool { return r.app.link.Peek() == linkStartFailed })
	if !r.shows("The Daemon did not start: exit status 1") {
		t.Fatalf("expected startup problem banner, saw %q", r.tt.Texts())
	}
	// Dismissing the initial problem reveals lineFirstStartFailed while still unconnected.
	r.app.dismissBanner()
	settle(r.tt)
	if !r.shows(lineFirstStartFailed) {
		t.Fatalf("expected %q after dismiss, saw %q", lineFirstStartFailed, r.tt.Texts())
	}
	// Also test auto-clearing the startup problem when the Daemon comes up without manual dismiss.
	r.app.startProblem.Set(r.app.cfg.StartProblem)
	settle(r.tt)
	d.opens()
	r.pump("recovered session list", func() bool { return len(r.app.convs.sessions.Peek()) == 1 })
	if r.app.startProblem.Peek() != "" || r.shows(lineFirstStartFailed) || r.shows("exit status 1") {
		t.Fatalf("startup failure banner persisted after recovery: startProblem=%q texts=%q", r.app.startProblem.Peek(), r.tt.Texts())
	}
}

// When both Daemon startup fails and window.json is corrupt, recovering the
// Daemon clears only the startup failure and still surfaces the corrupt prefs warning.
func TestCorruptPrefsSurvivesInitialDaemonStartFailure(t *testing.T) {
	prefsPath := t.TempDir() + "/window.json"
	if err := os.WriteFile(prefsPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := &fakeDaemon{keySet: true, events: make(chan core.Event, 1), cut: make(chan error), listed: []contract.SessionInfo{{ID: "s1", Title: "Recovered"}}}
	d := &tellingDaemon{fakeDaemon: fake, asked: make(chan struct{}), refuse: make(chan error), tell: make(chan chan struct{})}
	r := &rig{t: t, daemon: fake, posts: make(chan func(), 256)}
	r.app = New(Config{
		Backend:      d,
		Post:         func(fn func()) { r.posts <- fn },
		Home:         "/Users/sam",
		PrefsPath:    prefsPath,
		StartProblem: "The Daemon did not start: exit status 1",
	})
	t.Cleanup(r.app.Close)
	r.tt = ui.NewTesterWith(r.app.View, rigWidth, rigHeight, ui.TesterOptions{})
	r.app.Start()

	<-d.asked
	d.refuse <- errGone
	r.pump("initial start failed", func() bool { return r.app.link.Peek() == linkStartFailed })
	if !r.shows("The Daemon did not start: exit status 1") {
		t.Fatalf("expected startup problem banner first, saw %q", r.tt.Texts())
	}
	// Failed send (giveBack writes a.problem), a subsequent send (clears a.problem),
	// and starting a new conversation while startProblem covers it must neither
	// leave a stale "not sent" error nor erase the corrupt prefs warning.
	r.app.giveBack(unsent{text: "retry me", why: "The message was not sent: daemon down."})
	settle(r.tt)
	r.app.submit(d, contract.MessageFollowUp, "hello again")
	if got := r.app.problem.Peek(); got != "" {
		t.Fatalf("subsequent send did not clear stale a.problem: %q", got)
	}
	r.app.startNew()
	settle(r.tt)
	d.opens()
	r.pump("daemon linked and recovered", func() bool { return r.app.startProblem.Peek() == "" && len(r.app.convs.sessions.Peek()) >= 1 })
	if r.shows("The message was not sent") {
		t.Fatalf("stale send error survived a subsequent send: %q", r.tt.Texts())
	}
	if !r.shows("Window settings could not be read") {
		t.Fatalf("corrupt prefs warning was lost after Daemon recovery: %q", r.tt.Texts())
	}
}
