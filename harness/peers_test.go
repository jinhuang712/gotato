package harness

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// serveOn serves handler on a socket until the test ends.
func serveOn(t *testing.T, socket string, handler http.Handler) {
	t.Helper()
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: testkit.HangLimit}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
}

// A stop asked of another Daemon waits as long as the processes of a task may
// take to end, which is longer than a look may take.
func TestAStopWaitsForTheTaskOfAnotherDaemon(t *testing.T) {
	t.Parallel()
	a, b := newDetachDesk(t)
	b.tasks.stopsWith(func() error {
		<-time.After(askTimeout + askTimeout/4)
		return nil
	})
	var body errorBody
	if status := a.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, &body); status != http.StatusOK {
		t.Errorf("the stop = %d %+v, want 200", status, body)
	}
}

// The person reads why a task was not stopped, from whichever Daemon has it.
func TestATaskThatDoesNotEndIsExplained(t *testing.T) {
	t.Parallel()
	a, b := newDetachDesk(t)
	const why = "a process of t1 does not end"
	b.tasks.stopsWith(func() error { return models.ErrorOf(models.CodeInvalidState, why) })
	for where, d := range map[string]*detachRig{"here": b, "elsewhere": a} {
		var body errorBody
		status := d.do(http.MethodPost, path(contract.RouteStopTask, "t1"), nil, &body)
		if status != http.StatusConflict || body.Code != string(models.CodeInvalidState) || !strings.Contains(body.Message, why) {
			t.Errorf("%s: the stop = %d %+v, want 409 and why", where, status, body)
		}
	}
}

// A Daemon that ends tells all the others so, also while none of them answers, and
// ends all the same. It asks nobody once the time it has to end is over.
func TestADaemonThatEndsWaitsForNoAnswer(t *testing.T) {
	t.Parallel()
	// A socket's path has a limit that t.TempDir passes.
	run, err := os.MkdirTemp("/tmp", "gs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(run) })
	sockets := []string{filepath.Join(run, "a"), filepath.Join(run, "b")}
	told := make(chan string, 2*len(sockets))
	r := newRig(t, nil, func(c *testConfig) { c.Peers = func() []string { return sockets } })
	for _, socket := range sockets {
		serveOn(t, socket, http.HandlerFunc(func(w http.ResponseWriter, asked *http.Request) {
			if !saysGone(asked, r.h.cfg.DataDir) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			told <- socket
			<-asked.Context().Done()
		}))
	}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	r.h.sayGone(over)
	if len(told) != 0 {
		t.Errorf("%d Daemons were told after the time was over, want none", len(told))
	}
	r.closes()
	heard := []string{testkit.Receive(t, "one Daemon to be told", told), testkit.Receive(t, "the other to be told", told)}
	slices.Sort(heard)
	if !slices.Equal(heard, sockets) {
		t.Errorf("the Daemons on %q were told, want those on %q", heard, sockets)
	}
}

// Only a Daemon on the same Sessions that says it is gone has this one look for
// what it left: a look is no such word, and neither is what a Client asks.
func TestOnlyADaemonOfTheDeskSaysItIsGone(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil, nil)
	gone := func(dir string) string { return "?" + url.Values{goneParam: {dir}}.Encode() }
	for name, tc := range map[string]struct {
		query            string
		forwarded, wants bool
	}{
		"a look":                {forwarded: true},
		"a Client":              {query: gone(r.h.cfg.DataDir)},
		"one of another desk":   {query: gone("/elsewhere"), forwarded: true},
		"one of the desk, last": {query: gone(r.h.cfg.DataDir), forwarded: true, wants: true},
	} {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, contract.RouteStatus+tc.query, http.NoBody)
		if tc.forwarded {
			request.Header.Set(httpapi.ForwardedHeader, "true")
		}
		answer := httptest.NewRecorder()
		r.h.Handler().ServeHTTP(answer, request)
		if left := r.h.peers.take(peerLook{})[""]; answer.Code != http.StatusOK || left != tc.wants {
			t.Errorf("%s: %d, and it is gone = %v, want %v", name, answer.Code, left, tc.wants)
		}
	}
	if r.h.peers.take(peerLook{})[""] {
		t.Error("one Daemon that is gone was acted on twice")
	}
}
