package harness

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// deskPeer is another Daemon on the Sessions of a rig, which a test speaks for.
// It runs one Session, answers a pause and a resume as answer does, and notes
// which of them it was asked for. It says it paused what paused lists, until it is
// asked for a resume, and calls onLook when it is asked what it runs.
type deskPeer struct {
	socket, dataDir string
	answer          func(w http.ResponseWriter, action string)

	mu       sync.Mutex
	runs     string
	asked    []string
	paused   []string
	onLook   func()
	failLook bool
}

func (d *deskPeer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == contract.RouteStatus {
		d.mu.Lock()
		onLook, failLook, runs, paused := d.onLook, d.failLook, d.runs, slices.Clone(d.paused)
		d.mu.Unlock()
		if onLook != nil {
			onLook()
		}
		if failLook {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var running []contract.RunningSession
		if runs != "" {
			running = []contract.RunningSession{{ID: runs}}
		}
		writeJSON(w, http.StatusOK, contract.Status{DataDir: d.dataDir, Running: running, Paused: paused})
		return
	}
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if r.Header.Get(httpapi.ForwardedHeader) == "" {
		action = "unforwarded " + action
	}
	d.mu.Lock()
	d.asked = append(d.asked, action)
	d.mu.Unlock()
	d.answer(w, action)
	if action == "resume" {
		d.mu.Lock()
		d.paused = nil
		d.mu.Unlock()
	}
}

func (d *deskPeer) at(session string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.runs = session
}

func (d *deskPeer) pauses(sessions ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.paused = sessions
}

func (d *deskPeer) looked(do func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onLook = do
}

func (d *deskPeer) wasAsked() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.asked)
}

// The answers a deskPeer gives.
func pausesAnew(w http.ResponseWriter, action string) {
	if action == "pause" {
		w.Header().Set(pauseNewHeader, "true")
	}
	w.WriteHeader(http.StatusNoContent)
}
func pausedAlready(w http.ResponseWriter, _ string) { w.WriteHeader(http.StatusNoContent) }
func runsNothing(w http.ResponseWriter, _ string) {
	writeError(w, models.ErrorOf(models.CodeInvalidState, "no run"))
}
func hasNoRoute(w http.ResponseWriter, _ string) { writeError(w, errNoRoute) }
func isBroken(w http.ResponseWriter, _ string) {
	failure := models.ErrorOf(models.CodeStoreFailure, "the store is down")
	failure.NotRun = true
	writeError(w, failure)
}

// isStuck pauses its part and cannot resume it.
func isStuck(w http.ResponseWriter, action string) {
	if action == "pause" {
		pausesAnew(w, action)
		return
	}
	isBroken(w, action)
}

// isSilent gives no answer at all.
func isSilent(http.ResponseWriter, string) { panic(http.ErrAbortHandler) }

// newDeskRig is a pauseRig with a peer for each of answers, asked in that order.
// Each runs the Session "other", which is none of the rig's.
func newDeskRig(t *testing.T, answers ...func(http.ResponseWriter, string)) (*pauseRig, []*deskPeer) {
	t.Helper()
	// A socket's path has a limit that t.TempDir passes.
	dir, err := os.MkdirTemp("/tmp", "gd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	peers, sockets := make([]*deskPeer, len(answers)), make([]string, len(answers))
	for i, answer := range answers {
		sockets[i] = filepath.Join(dir, string(rune('a'+i))+".sock")
		peers[i] = &deskPeer{socket: sockets[i], answer: answer, runs: "other-" + string(rune('a'+i))}
	}
	p := newPauseRig(t, func(c *testConfig) {
		c.Peers = func() []string { return sockets }
		for _, peer := range peers {
			peer.dataDir = c.DataDir
		}
	})
	for _, peer := range peers {
		listener, err := net.Listen("unix", peer.socket)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewUnstartedServer(peer)
		_ = server.Listener.Close()
		server.Listener = listener
		server.Start()
		t.Cleanup(server.Close)
	}
	return p, peers
}

// helpedBy has peer run a helper of the Session, one that is idle here and has
// nothing to report.
func (p *pauseRig) helpedBy(peer *deskPeer, session string) {
	p.t.Helper()
	peer.at(p.helper(session, contract.SpawnModeWait, "hello"))
}

// A pause that one Daemon of the desk cannot make is taken back where it is new,
// here and in the others, and nowhere else.
func TestAPauseThatOneDaemonRefusesIsTakenBack(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, pausesAnew, pausedAlready, isBroken, pausesAnew)
	main := p.start("work main")
	p.helpedBy(peers[2], main)
	err := p.client.Pause(t.Context(), main)
	if !client.IsCode(err, string(models.CodeStoreFailure)) {
		t.Fatalf("pause = %v, want the failure of the third Daemon", err)
	}
	for i, want := range [][]string{{"pause", "resume"}, {"pause"}, {"pause"}, nil} {
		if got := peers[i].wasAsked(); !slices.Equal(got, want) {
			t.Errorf("Daemon %d was asked to %q, want %q", i+1, got, want)
		}
	}
	if keys := p.heldBy(main); len(keys) != 0 {
		t.Errorf("the Run here is still held by %q", keys)
	}
	p.shows(main, "")
}

// A pause that was in force here before is not taken back with one that fails.
func TestAPauseThatOneDaemonRefusesKeepsTheFirst(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, isBroken)
	main := p.start("work main")
	p.helpedBy(peers[0], main)
	if _, err := p.h.pause(t.Context(), personHold(main), main, ""); err != nil {
		t.Fatal(err)
	}
	if err := p.client.Pause(t.Context(), main); err == nil {
		t.Fatal("the pause did not fail")
	}
	if keys := p.heldBy(main); !slices.Equal(keys, []string{personHold(main)}) {
		t.Errorf("the Run is held by %q, want by the first pause", keys)
	}
}

// A Daemon of a version that cannot pause hinders no pause of what it does not
// run. When it runs a helper of the Session, the pause would leave that going.
func TestAPauseGoesPastADaemonThatCannotPause(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, hasNoRoute)
	main := p.start("work main")
	p.pause(main)
	p.shows(main, contract.PausePausing)
	p.resume(main)
	p.shows(main, "")

	p.helpedBy(peers[0], main)
	if err := p.client.Pause(t.Context(), main); !client.IsCode(err, string(models.CodeInvalidState)) || !strings.Contains(err.Error(), "older version") {
		t.Errorf("a pause that leaves a helper going = %v, want invalid_state of an older version", err)
	}
	if keys := p.heldBy(main); len(keys) != 0 {
		t.Errorf("the Run here is still held by %q", keys)
	}
}

// A Daemon that fails or does not answer hinders no pause and no resume of what
// it does not run.
func TestAPauseGoesPastABrokenDaemonOnOtherWork(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, isBroken, isSilent)
	main := p.start("work main")
	p.pause(main)
	p.shows(main, contract.PausePausing)
	p.open("main")
	p.parks(main)
	p.resume(main)
	p.done(main, 1)
	for _, peer := range peers {
		if got := peer.wasAsked(); !slices.Equal(got, []string{"pause", "resume"}) {
			t.Errorf("a Daemon was asked to %q", got)
		}
	}
}

// A pause that fails and that one Daemon cannot take back does not say that
// nothing was done.
func TestAPauseThatStaysInOneDaemonSaysSo(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		first  func(http.ResponseWriter, string)
		notRun bool
	}{
		"taken back":     {pausesAnew, true},
		"not taken back": {isStuck, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, peers := newDeskRig(t, c.first, isBroken)
			main := p.start("work main")
			p.helpedBy(peers[1], main)
			err := p.h.pauseDesk(t.Context(), main)
			if !models.IsCode(err, models.CodeStoreFailure) || models.NotRun(err) != c.notRun {
				t.Errorf("pause = %v with NotRun %v, want a store failure with %v", err, models.NotRun(err), c.notRun)
			}
			if got := peers[0].wasAsked(); !slices.Equal(got, []string{"pause", "resume"}) {
				t.Errorf("the first Daemon was asked to %q", got)
			}
		})
	}
}

// A pause that takes the place of one that is about to be lifted everywhere, and
// then fails, leaves nothing of that one in another Daemon.
func TestAPauseThatFailsStillEndsTheOneBefore(t *testing.T) {
	t.Parallel()
	for name, here := range map[string]bool{"in this Daemon": true, "in another": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var broken atomic.Bool
			p, peers := newDeskRig(t, pausedAlready, func(w http.ResponseWriter, action string) {
				if broken.Load() {
					isBroken(w, action)
					return
				}
				pausedAlready(w, action)
			})
			main := p.start("answer main")
			near := p.helper(main, contract.SpawnModeNotify, "work near")
			p.calling("near")
			p.helpedBy(peers[1], main)
			p.pause(main)

			hold, changing := personHold(main), &p.h.pauses.changing
			unlock, failed := sync.OnceFunc(changing.lock(hold)), make(chan error, 1)
			defer unlock()
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			go func() { failed <- p.h.pauseDesk(ctx, main) }()
			eventually(t, "the pause to wait its turn", func() bool { return changing.users(hold) == 2 })
			p.open("main")
			eventually(t, "the first pause to be over", func() bool { return p.h.pauses.isClosing(hold) })
			want := []string{"pause", "pause", "resume"}
			if here {
				want = []string{"pause", "resume"}
				leave()
			} else {
				broken.Store(true)
			}
			unlock()
			if err := <-failed; err == nil {
				t.Fatal("the pause did not fail")
			}
			eventually(t, "the other Daemon to be told", func() bool { return slices.Equal(peers[0].wasAsked(), want) })
			p.open("near")
			p.done(near, 1)
			if got := peers[0].wasAsked(); !slices.Equal(got, want) {
				t.Errorf("the other Daemon was asked to %q, want %q", got, want)
			}
		})
	}
}

// A resume that one Daemon fails reaches the rest, and says that some of it was
// done.
func TestAPauseIsLiftedPastADaemonThatFails(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, isBroken, pausesAnew)
	main := p.start("work main")
	p.helpedBy(peers[0], main)
	if _, err := p.h.pause(t.Context(), personHold(main), main, ""); err != nil {
		t.Fatal(err)
	}
	err := p.h.resumeDesk(t.Context(), main)
	if !models.IsCode(err, models.CodeStoreFailure) || models.NotRun(err) {
		t.Errorf("resume = %v, want a store failure that does not say nothing was done", err)
	}
	if keys := p.heldBy(main); len(keys) != 0 || !slices.Equal(peers[1].wasAsked(), []string{"resume"}) {
		t.Errorf("held here by %q, and the second Daemon was asked to %q", keys, peers[1].wasAsked())
	}
}

// What nothing runs anywhere is answered as this Daemon alone would.
func TestAPauseOfWhatNoDaemonRunsIsRefused(t *testing.T) {
	t.Parallel()
	p, _ := newDeskRig(t, runsNothing)
	idle := p.create(t.TempDir()).ID
	for name, call := range map[string]func(string) error{
		"pause":  func(id string) error { return p.client.Pause(t.Context(), id) },
		"resume": func(id string) error { return p.client.Resume(t.Context(), id) },
	} {
		if err := call(idle); !client.IsCode(err, string(models.CodeInvalidState)) {
			t.Errorf("%s of an idle Session = %v, want invalid_state", name, err)
		}
		if err := call("nobody"); !client.IsCode(err, string(models.CodeNotFound)) {
			t.Errorf("%s of an unknown Session = %v, want not_found", name, err)
		}
	}
}

// The other Daemons are told to resume once the Session that was paused with its
// helpers goes idle. They are not when it was idle all along: its pause is not
// over with the last helper here.
func TestLeavePausesTellsTheDeskOfTheEndOfTheSession(t *testing.T) {
	t.Parallel()
	p, peers := newDeskRig(t, pausesAnew)
	main := p.start("answer main")
	p.pause(main)
	p.open("main")
	p.done(main, 1)
	eventually(t, "the resume", func() bool { return slices.Equal(peers[0].wasAsked(), []string{"pause", "resume"}) })

	idle := p.create(t.TempDir()).ID
	near := p.helper(idle, contract.SpawnModeNotify, "work near")
	p.calling("near")
	p.pause(idle)
	p.open("near")
	p.parks(near)
	if status := p.stop(near); status >= http.StatusBadRequest {
		t.Fatalf("stop = %d", status)
	}
	eventually(t, "the helper to end", func() bool { return !p.h.isAdmitted(near) })
	time.Sleep(20 * pollEvery)
	if got := peers[0].wasAsked(); !slices.Equal(got, []string{"pause", "resume", "pause"}) {
		t.Errorf("the other Daemon was asked to %q, want no resume of the second pause", got)
	}
}

// When the root runs in another Daemon, resume lifts that Daemon first so a
// multi-turn helper here cannot rejoin its Status.Paused mid-resume.
func TestResumeLiftsTheRootDaemonBeforeLocalHelpers(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var rootPeer *deskPeer
	p, peers := newDeskRig(t, func(w http.ResponseWriter, action string) {
		if action == "resume" {
			once.Do(func() { close(entered) })
			<-release
			rootPeer.pauses()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	rootPeer = peers[0]
	main := p.create(t.TempDir()).ID
	near := p.helper(main, contract.SpawnModeNotify, "work near")
	p.calling("near")
	peers[0].at(main)
	peers[0].pauses(main)
	p.h.look(t.Context())
	p.pause(main)
	p.open("near")
	p.parks(near)

	resumed := make(chan error, 1)
	go func() { resumed <- p.client.Resume(t.Context(), main) }()
	<-entered
	p.shows(near, contract.PausePaused)
	if got := p.act.Calls(); got != 0 {
		t.Errorf("local helper ran %d tool calls before the root Daemon resumed", got)
	}
	close(release)
	if err := <-resumed; err != nil {
		t.Fatalf("resume: %v", err)
	}
	p.done(near, 1)
	if got := p.act.Calls(); got != 1 {
		t.Errorf("local helper ran %d tool calls, want 1", got)
	}
}

// A previously idle peer that wakes a helper between the initial look and
// lifting the root Daemon is discovered after the root resumes and resumed too.
func TestResumeReachesAPeerThatWokeBeforeRootLifted(t *testing.T) {
	t.Parallel()
	var wakeOnce sync.Once
	var latePeer *deskPeer
	var helperID string
	p, peers := newDeskRig(t,
		func(w http.ResponseWriter, action string) {
			if action == "resume" {
				wakeOnce.Do(func() { latePeer.at(helperID) })
			}
			w.WriteHeader(http.StatusNoContent)
		},
		pausedAlready,
	)
	latePeer = peers[1]
	latePeer.at("") // starts idle, omitted from initial peersAtWork
	main := p.create(t.TempDir()).ID
	helperID = p.helper(main, contract.SpawnModeNotify, "hello")
	p.done(helperID, 1)
	eventually(t, "the report", func() bool { return !p.h.isAdmitted(main) && p.session(main).Helpers == 0 })
	peers[0].at(main)
	peers[0].pauses(main)
	p.h.look(t.Context())

	if err := p.client.Resume(t.Context(), main); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got := latePeer.wasAsked(); !slices.Equal(got, []string{"resume"}) {
		t.Errorf("late peer was asked to %q, want [resume]", got)
	}
}

// While pauseDesk fans out across peers, Status.Paused does not advertise an
// uncommitted pause; a peer ordered after the failing peer that already held a
// helper under the same root is untouched by rollback, and a remote root is
// paused last so it never advertises before other peers accept.
func TestPauseDeskDoesNotAdvertiseBeforeCommitAndPreservesLaterHolds(t *testing.T) {
	t.Parallel()
	var advertisedDuringFanOut atomic.Bool
	var rigRef *pauseRig
	p, peers := newDeskRig(t,
		func(w http.ResponseWriter, action string) {
			if action == "pause" && len(rigRef.h.pauses.personPaused()) > 0 {
				advertisedDuringFanOut.Store(true)
			}
			isBroken(w, action)
		},
		pausedAlready,
	)
	rigRef = p
	main := p.start("work main")
	p.helpedBy(peers[0], main)
	p.helpedBy(peers[1], main) // preexisting hold ordered after the failing peer

	if err := p.client.Pause(t.Context(), main); !client.IsCode(err, string(models.CodeStoreFailure)) {
		t.Fatalf("pause = %v, want store failure", err)
	}
	if advertisedDuringFanOut.Load() {
		t.Error("Status.Paused advertised root before all peers accepted")
	}
	if got := peers[1].wasAsked(); len(got) != 0 {
		t.Errorf("uncontacted peer with preexisting hold was asked to %q, want nil", got)
	}
	if keys := p.heldBy(main); len(keys) != 0 {
		t.Errorf("root is still held locally by %q", keys)
	}

	// When root runs on peer 0 and peer 1 refuses, peer 0 is ordered last and never paused.
	p2, peers2 := newDeskRig(t, pausesAnew, isBroken)
	remote := p2.create(t.TempDir()).ID
	peers2[0].at(remote)
	p2.helpedBy(peers2[1], remote)
	if err := p2.client.Pause(t.Context(), remote); !client.IsCode(err, string(models.CodeStoreFailure)) {
		t.Fatalf("remote pause = %v, want store failure", err)
	}
	if got := peers2[0].wasAsked(); len(got) != 0 {
		t.Errorf("remote root peer was asked to %q before failing peer, want nil", got)
	}

	// A forwarded/local pause that fails during pauseRuns never advertises Status.Paused.
	p3, records := newProbedRig(t)
	localRoot := p3.start("work local")
	var advertisedOnLocalFail atomic.Bool
	records.probe(func(session string) error {
		if session == localRoot {
			if len(p3.h.pauses.personPaused()) > 0 {
				advertisedOnLocalFail.Store(true)
			}
			return errors.New("store down")
		}
		return nil
	})
	if _, err := p3.h.pause(t.Context(), personHold(localRoot), localRoot, ""); err == nil {
		t.Fatal("local pause succeeded despite store failure")
	}
	if advertisedOnLocalFail.Load() {
		t.Error("Status.Paused advertised local root while pauseRuns was failing")
	}

	// When a local helper of a remote root exits and marks the local hold closing,
	// renewing and failing a repeat pause does not lift the remote root's pause.
	p4, peers4 := newDeskRig(t, pausedAlready, isBroken)
	rem := p4.create(t.TempDir()).ID
	p4.helpedBy(peers4[1], rem)
	near := p4.helper(rem, contract.SpawnModeNotify, "work near")
	p4.calling("near")
	eventually(t, "near alone to be at work", func() bool { return slices.Equal(p4.h.workingUnder(t.Context(), rem), []string{near}) })
	// [CONCURRENCY] the remote pause is told of only now: a helper that starts once a background look has seen it joins it, and never comes to its model call.
	peers4[0].at(rem)
	peers4[0].pauses(rem)
	p4.h.look(t.Context())
	name := personHold(rem)
	if _, err := p4.h.pause(t.Context(), name, rem, ""); err != nil {
		t.Fatal(err)
	}
	p4.h.pauses.mu.Lock()
	p4.h.pauses.leaveLocked(near)
	p4.h.pauses.mu.Unlock()
	if !p4.h.pauses.isClosing(name) {
		t.Fatal("the local hold is not closing once its last helper left")
	}
	if err := p4.client.Pause(t.Context(), rem); !client.IsCode(err, string(models.CodeStoreFailure)) {
		t.Fatalf("repeat pause = %v, want store failure", err)
	}
	if got := peers4[0].wasAsked(); len(got) != 0 {
		t.Errorf("remote root peer was asked to %q after helper-only closure renewal, want nil", got)
	}
}
