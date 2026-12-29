package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/processgroup"
	"github.com/jinhuang712/gotato/models"
)

// askTimeout bounds how long another Daemon may take to answer a look.
const askTimeout = time.Second

// stopAskTimeout bounds how long another Daemon may take to stop a background
// task. It answers once the processes of the task ended, or did not.
const stopAskTimeout = processgroup.StopLimit + askTimeout

// peerLook is what a look found: the Sessions and the count of background tasks
// that run in the other Daemons, the sockets of those, those nobody listens on,
// those currently backed off after timing out, and whether one Daemon is younger.
type peerLook struct {
	at             map[string]peerRun
	daemons        map[string]bool
	dead           map[string]bool
	silent         map[string]silentPeer
	youngerSockets map[string]bool
	tasks          int
	younger        bool
}

// peerProbe is the result of probing one peer Daemon socket.
type peerProbe struct {
	socket  string
	status  contract.Status
	err     error
	skipped bool
	backed  silentPeer
}

// askPeers asks each other Daemon what it runs in parallel. before is what the
// last look found, and silent holds backoff deadlines for unresponsive peers.
func (h *Harness) askPeers(ctx context.Context, before map[string]peerRun, silent map[string]silentPeer, youngerBefore map[string]bool) peerLook {
	sockets := h.cfg.Peers()
	results := h.probePeers(ctx, sockets, silent)
	return mergePeerProbes(h.cfg.DataDir, h.started, before, youngerBefore, results)
}

func (h *Harness) probePeers(ctx context.Context, sockets []string, silent map[string]silentPeer) []peerProbe {
	now := time.Now()
	results := make([]peerProbe, len(sockets))
	var wg sync.WaitGroup
	for i, socket := range sockets {
		if backed, ok := silent[socket]; ok && now.Before(backed.until) {
			results[i] = peerProbe{socket: socket, skipped: true, backed: backed}
			continue
		}
		wg.Go(func() {
			status, err := statusOf(ctx, socket)
			results[i] = peerProbe{socket: socket, status: status, err: err}
		})
	}
	wg.Wait()
	return results
}

type peerMerger struct {
	dataDir       string
	started, now  time.Time
	before        map[string]peerRun
	youngerBefore map[string]bool
}

func mergePeerProbes(dataDir string, started time.Time, before map[string]peerRun, youngerBefore map[string]bool, results []peerProbe) peerLook {
	found := peerLook{
		at:             map[string]peerRun{},
		daemons:        map[string]bool{},
		dead:           map[string]bool{},
		silent:         map[string]silentPeer{},
		youngerSockets: map[string]bool{},
	}
	m := peerMerger{dataDir: dataDir, started: started, now: time.Now(), before: before, youngerBefore: youngerBefore}
	// [CONCURRENCY] apply live peer observations before cached/backed-off entries so stale ownership never overwrites fresh evidence.
	for _, r := range results {
		if !r.skipped && r.err == nil {
			m.applyLive(&found, r)
		}
	}
	for _, r := range results {
		if r.skipped || r.err != nil {
			m.applyOther(&found, r)
		}
	}
	return found
}

func (m peerMerger) applyLive(found *peerLook, r peerProbe) {
	if r.status.DataDir != m.dataDir {
		return
	}
	found.daemons[r.socket] = true
	if !r.status.Draining && r.status.StartedAt.After(m.started) {
		found.younger = true
		found.youngerSockets[r.socket] = true
	}
	found.tasks += r.status.Leases.Tasks
	for _, session := range r.status.Running {
		found.at[session.ID] = peerRun{
			socket: r.socket, title: session.Title, pause: session.Pause,
			byPerson: slices.Contains(r.status.Paused, session.ID),
		}
	}
}

func (m peerMerger) applyOther(found *peerLook, r peerProbe) {
	switch {
	case r.skipped:
		found.daemons[r.socket] = true
		found.silent[r.socket] = r.backed
		if r.backed.younger {
			found.younger = true
			found.youngerSockets[r.socket] = true
		}
		copyMissingRuns(found.at, m.before, r.socket)
	case isGone(r.err):
		found.dead[r.socket] = true
	default:
		found.daemons[r.socket] = true
		wasYounger := m.youngerBefore[r.socket]
		found.silent[r.socket] = silentPeer{until: m.now.Add(silentPeerBackoff), younger: wasYounger}
		if wasYounger {
			found.younger = true
			found.youngerSockets[r.socket] = true
		}
		// [LIVENESS] a Daemon that is slow once keeps its Sessions, so their streams do not move back and forth.
		copyMissingRuns(found.at, m.before, r.socket)
	}
}

// copyMissingRuns copies cached runs on socket into dst without overwriting
// sessions already claimed by a live probe.
func copyMissingRuns(dst, src map[string]peerRun, socket string) {
	for id, run := range src {
		if run.socket != socket {
			continue
		}
		if _, fresh := dst[id]; !fresh {
			dst[id] = run
		}
	}
}

// goneParam is the parameter of RouteStatus with which a Daemon that asks for the
// last time says that it is gone. It has the data directory of that one. An older
// Daemon answers as it does without it.
const goneParam = "gone"

// sayGone tells the other Daemons that the Runs of this one are over, so that one
// that never saw it looks for the reports they left. Nobody has to hear it.
func (h *Harness) sayGone(ctx context.Context) {
	if h.cfg.Peers == nil {
		return
	}
	// [LIVENESS] all are told at once, in one askTimeout and the time of the caller, so one that is silent holds up neither the end nor the others.
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	path := contract.RouteStatus + "?" + url.Values{goneParam: {h.cfg.DataDir}}.Encode()
	var told sync.WaitGroup
	for _, socket := range h.cfg.Peers() {
		told.Go(func() { _, _ = exchange(ctx, socket, http.MethodGet, path, nil) })
	}
	told.Wait()
}

// saysGone reports whether r is what a Daemon on the data directory dir says in
// sayGone.
func saysGone(r *http.Request, dir string) bool {
	said := r.URL.Query()
	return isForwarded(r) && said.Has(goneParam) && said.Get(goneParam) == dir
}

// runsOn returns the part of at that runs in the Daemon on socket.
func runsOn(at map[string]peerRun, socket string) map[string]peerRun {
	out := maps.Clone(at)
	maps.DeleteFunc(out, func(_ string, run peerRun) bool { return run.socket != socket })
	return out
}

// routeOf fills the {id} of a route pattern with an escaped id.
func routeOf(pattern, id string) string {
	return strings.Replace(pattern, "{id}", url.PathEscape(id), 1)
}

// statusOf asks the Daemon on socket about itself.
func statusOf(ctx context.Context, socket string) (contract.Status, error) {
	var status contract.Status
	err := ask(ctx, socket, http.MethodGet, contract.RouteStatus, &status)
	return status, err
}

// ask sends the Daemon on socket a request that it answers for itself alone,
// and decodes its answer into out, when out is not nil.
func ask(ctx context.Context, socket, method, path string, out any) error {
	return askWithin(ctx, askTimeout, socket, peerRequest{method: method, path: path, into: out})
}

// peerRequest is a request to another Daemon. Its answer is decoded into the
// field into, when that is set.
type peerRequest struct {
	method, path string
	into         any
}

// askWithin is ask for a request whose answer may take as long as within.
func askWithin(ctx context.Context, within time.Duration, socket string, request peerRequest) error {
	// [LIVENESS] a Daemon that does not answer holds the caller for within at most; a Client that goes away does not make it look gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), within)
	defer cancel()
	_, err := exchange(ctx, socket, request.method, request.path, request.into)
	return err
}

// exchange is ask for as long as ctx lets it, and returns the header of the
// answer too.
func exchange(ctx context.Context, socket, method, path string, out any) (http.Header, error) {
	to := peerPlace(socket)
	request, err := http.NewRequestWithContext(ctx, method, to.base()+path, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("harness: ask the Daemon on %s: %w", socket, err)
	}
	request.Header.Set(httpapi.ForwardedHeader, "true")
	response, err := to.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("harness: ask the Daemon on %s: %w", socket, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode/100 != 2 {
		return nil, peerError(socket, response)
	}
	if out == nil {
		return response.Header, nil
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return nil, fmt.Errorf("harness: read the answer of the Daemon on %s: %w", socket, err)
	}
	return response.Header, nil
}

// errorBody is the body of an error answer, as httpapi.WriteError writes it.
type errorBody struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message"`
	NotRun    bool   `json:"not_run,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
	Writer    string `json:"writer,omitempty"`
}

// olderNoRoute is what a Daemon of version 0.3.10 or older says of a route it
// does not have, which it gives the code not_found.
const olderNoRoute = "not_found: harness: no such route"

// peerError is the error that the Daemon on socket answered, with its code when
// it gave one. It is errNoRoute from an older one that has no such route.
func peerError(socket string, response *http.Response) error {
	var body errorBody
	if json.NewDecoder(io.LimitReader(response.Body, contract.MaxBodyBytes)).Decode(&body) != nil || body.Code == "" {
		return fmt.Errorf("harness: the Daemon on %s answered %s", socket, response.Status)
	}
	// [WORKAROUND] an older Daemon finishes its Runs beside this one; its words can go once nobody upgrades from 0.3.10.
	if body.Code == contract.CodeNoRoute || body.Message == olderNoRoute {
		return fmt.Errorf("harness: the Daemon on %s answered: %w", socket, errNoRoute)
	}
	err := models.ErrorOf(models.ErrorCode(body.Code), body.Message)
	err.NotRun, err.Retryable = body.NotRun, body.Retryable
	return fmt.Errorf("harness: the Daemon on %s answered: %w", socket, err)
}
