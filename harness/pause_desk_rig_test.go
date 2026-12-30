package harness

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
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
		WriteJSON(w, http.StatusOK, contract.Status{DataDir: d.dataDir, Running: running, Paused: paused})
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

// fails has the peer answer no more what it runs, or answer it again.
func (d *deskPeer) fails(failLook bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failLook = failLook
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
	WriteError(w, models.ErrorOf(models.CodeInvalidState, "no run"))
}
func hasNoRoute(w http.ResponseWriter, _ string) {
	WriteJSON(w, http.StatusNotFound, errorBody{Code: string(models.CodeNotFound), Message: olderNoRoute})
}
func isBroken(w http.ResponseWriter, _ string) {
	failure := models.ErrorOf(models.CodeStoreFailure, "the store is down")
	failure.NotRun = true
	WriteError(w, failure)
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
