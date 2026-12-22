package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const (
	// lookEvery is how often the Harness looks at the other Daemons.
	lookEvery = time.Second
	// askTimeout bounds how long another Daemon may take to answer a look.
	askTimeout = time.Second
	// eventStream is the content type of a stream.
	eventStream = "text/event-stream"
	// sseWriteTimeout bounds flushing one SSE frame to a downstream client.
	sseWriteTimeout = 30 * time.Second
	// maxSSEFrameBytes caps one forwarded SSE frame to protect memory while
	// accommodating large valid events such as SessionRewound transcripts.
	maxSSEFrameBytes = 64 << 20
	// maxRetainedFrameBytes releases oversized SSE frame buffers after flushing.
	maxRetainedFrameBytes = 64 << 10
)

// peerSilent is the message of a request whose Session runs in another Daemon
// that took the request and gave no answer.
const peerSilent = "harness: the Daemon that runs this conversation does not answer"

// peers is what the Harness knows of the other Daemons on the same Sessions.
// A desk has two after an upgrade, or when the window and the headless command
// run side by side. Each Session runs in one of them, and a request for a
// Session that runs in another is forwarded there, so a Client talks to one
// Daemon and sees every Run.
type peers struct {
	// looking lets one look go at a time.
	looking sync.Mutex

	mu sync.Mutex
	// at holds the Sessions that run in another Daemon, by ID.
	at map[string]peerRun
	// tasks counts the background tasks that run in the other Daemons.
	tasks int
	// streams are the Session streams open here for Clients.
	streams map[*openStream]struct{}
}

// peerRun is a Session that runs in another Daemon: the Daemon's socket, and
// the title and the pause it shows. The zero value is none.
type peerRun struct {
	socket string
	title  string
	pause  string
	// byPerson says a person paused it with the helpers it depends on
	// (contract.Status.Paused).
	byPerson bool
}

// openStream is a Session's stream open for a Client: where it is read, a
// socket or "" for here, and what ends it so that the Client opens it again.
type openStream struct {
	session string
	source  string
	move    context.CancelFunc
}

// lookAround looks at the other Daemons until the Harness closes.
func (h *Harness) lookAround() {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-tick.C:
			h.look(h.ctx)
		}
	}
}

// look asks the other Daemons which Sessions they run, and acts on what
// changed: the Clients are told, and a stream read in the wrong place moves.
func (h *Harness) look(ctx context.Context) {
	if h.cfg.Peers == nil {
		return
	}
	p := &h.peers
	p.looking.Lock()
	defer p.looking.Unlock()
	p.mu.Lock()
	before, tasksBefore := p.at, p.tasks
	p.mu.Unlock()
	at, tasks := h.askPeers(ctx, before)
	p.mu.Lock()
	p.at, p.tasks = at, tasks
	p.mu.Unlock()
	for id, run := range before {
		if at[id].socket != run.socket {
			h.unsettle(id)
		}
	}
	// Every look moves them, also one that changed nothing: a stream may have opened by the look before.
	h.moveStreams()
	if !maps.Equal(before, at) {
		h.hub.send(contract.NoticeSessions)
	}
	if tasks != tasksBefore {
		h.hub.send(contract.NoticeTasks)
	}
}

// askPeers asks each other Daemon which Sessions it runs and how many
// background tasks. before is what the last look found.
func (h *Harness) askPeers(ctx context.Context, before map[string]peerRun) (at map[string]peerRun, tasks int) {
	at = map[string]peerRun{}
	for _, socket := range h.cfg.Peers() {
		status, err := statusOf(ctx, socket)
		switch {
		case err == nil && status.DataDir == h.cfg.DataDir:
			tasks += status.Leases.Tasks
			for _, session := range status.Running {
				at[session.ID] = peerRun{
					socket: socket, title: session.Title, pause: session.Pause,
					byPerson: slices.Contains(status.Paused, session.ID),
				}
			}
		case err != nil && !isGone(err):
			// [LIVENESS] a Daemon that is slow once keeps its Sessions, so their streams do not move back and forth.
			maps.Copy(at, runsAt(before, socket))
		}
	}
	return at, tasks
}

// runsAt returns the part of at that runs in the Daemon on socket.
func runsAt(at map[string]peerRun, socket string) map[string]peerRun {
	out := maps.Clone(at)
	maps.DeleteFunc(out, func(_ string, run peerRun) bool { return run.socket != socket })
	return out
}

// runElsewhere is the Session as another Daemon runs it, by the last look, or
// none when no other does or this one does.
func (h *Harness) runElsewhere(id string) peerRun {
	if h.isRunning(id) {
		return peerRun{}
	}
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	return h.peers.at[id]
}

// elsewhere looks now, and returns the socket of the other Daemon that runs
// the Session of the request, or "" when the request is to be served here.
func (h *Harness) elsewhere(r *http.Request) string {
	id := r.PathValue("id")
	// [LIVENESS] a forwarded request is served where it arrives, so two Daemons never send one back and forth.
	if isForwarded(r) || h.isRunning(id) {
		return ""
	}
	h.look(r.Context())
	return h.runElsewhere(id).socket
}

// isForwarded reports whether another Daemon sent the request here.
func isForwarded(r *http.Request) bool { return r.Header.Get(httpapi.ForwardedHeader) != "" }

// whereItRuns serves a request for a Session in the Daemon that runs it: next
// when that is this one or none.
func (h *Harness) whereItRuns(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if socket := h.elsewhere(r); socket != "" && forward(w, r, socket) {
			if r.Method != http.MethodGet {
				// The other Daemon told its own Clients of what changed.
				h.hub.send(contract.NoticeSessions)
			}
			return
		}
		if h.forwardRemote(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Harness) registerPeerStream(id, source string, move context.CancelFunc) func() {
	if h.cfg.Peers == nil {
		return func() {}
	}
	stream := &openStream{session: id, source: source, move: move}
	h.peers.mu.Lock()
	h.peers.streams[stream] = struct{}{}
	h.peers.mu.Unlock()
	return func() {
		h.peers.mu.Lock()
		delete(h.peers.streams, stream)
		h.peers.mu.Unlock()
	}
}

func (h *Harness) servePeerStream(w http.ResponseWriter, r *http.Request, target streamTarget) bool {
	resp, handled := dialPeer(w, r, target.socket)
	if !handled {
		return false
	}
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
		defer h.registerPeerStream(target.id, target.socket, target.move)()
		relayResponse(w, resp)
	}
	return true
}

// moveStreams ends each open stream that is read elsewhere than where its
// Session runs now.
func (h *Harness) moveStreams() {
	h.peers.mu.Lock()
	open := slices.Collect(maps.Keys(h.peers.streams))
	h.peers.mu.Unlock()
	for _, stream := range open {
		if h.runElsewhere(stream.session).socket != stream.source {
			stream.move()
		}
	}
}

// tasksElsewhere lists the background tasks of the other Daemons.
func (h *Harness) tasksElsewhere(ctx context.Context) []contract.TaskInfo {
	if h.cfg.Peers == nil {
		return nil
	}
	var tasks []contract.TaskInfo
	for _, socket := range h.cfg.Peers() {
		var list contract.TaskList
		if status, err := statusOf(ctx, socket); err != nil || status.DataDir != h.cfg.DataDir {
			continue
		}
		if ask(ctx, socket, http.MethodGet, contract.RouteTasks, &list) == nil {
			tasks = append(tasks, list.Tasks...)
		}
	}
	return tasks
}

// stopTaskElsewhere stops a background task of another Daemon, and reports
// whether one had it.
func (h *Harness) stopTaskElsewhere(ctx context.Context, id string) bool {
	if h.cfg.Peers == nil {
		return false
	}
	return slices.ContainsFunc(h.cfg.Peers(), func(socket string) bool {
		return ask(ctx, socket, http.MethodPost, routeOf(contract.RouteStopTask, id), nil) == nil
	})
}

// taskOutputElsewhere reads the output of a background task of another Daemon,
// which path asks for. It fails with errNoTask when none has the task.
func (h *Harness) taskOutputElsewhere(ctx context.Context, path string) (contract.TaskOutput, error) {
	var failed error = errNoTask
	if h.cfg.Peers == nil {
		return contract.TaskOutput{}, failed
	}
	for _, socket := range h.cfg.Peers() {
		var out contract.TaskOutput
		err := ask(ctx, socket, http.MethodGet, path, &out)
		if err == nil {
			return out, nil
		}
		if !isGone(err) && !isNotFound(err) {
			failed = err
		}
	}
	return contract.TaskOutput{}, failed
}

// stopTasksOf stops the background tasks that a deleted Session left in other
// Daemons, which would keep those alive with nothing to show for it.
func (h *Harness) stopTasksOf(ctx context.Context, session string) {
	for _, task := range h.tasksElsewhere(ctx) {
		if task.Session == session && task.Running {
			h.stopTaskElsewhere(ctx, task.ID)
		}
	}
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
	// [LIVENESS] a Daemon that does not answer holds a look for askTimeout at most; a Client that goes away does not make it look gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askTimeout)
	defer cancel()
	_, err := exchange(ctx, socket, method, path, out)
	return err
}

// exchange is ask for as long as ctx lets it, and returns the header of the
// answer too.
func exchange(ctx context.Context, socket, method, path string, out any) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, method, peerURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("harness: ask the Daemon on %s: %w", socket, err)
	}
	request.Header.Set(httpapi.ForwardedHeader, "true")
	response, err := peerClient(socket).Do(request)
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

// peerError is the error that the Daemon on socket answered, with its code when
// it gave one. It is errNoRoute from an older one that has no such route.
func peerError(socket string, response *http.Response) error {
	var body errorBody
	if json.NewDecoder(io.LimitReader(response.Body, maxBody)).Decode(&body) != nil || body.Code == "" {
		return fmt.Errorf("harness: the Daemon on %s answered %s", socket, response.Status)
	}
	if body.Message == errNoRoute.Error() {
		return fmt.Errorf("harness: the Daemon on %s answered: %w", socket, errNoRoute)
	}
	err := models.ErrorOf(models.ErrorCode(body.Code), body.Message)
	err.NotRun, err.Retryable = body.NotRun, body.Retryable
	return fmt.Errorf("harness: the Daemon on %s answered: %w", socket, err)
}

// forward sends the request to the Daemon on socket and passes its answer on
// as it arrives. It reports false, with the request as it was, when that
// Daemon is gone, so that the request is served here.
func forward(w http.ResponseWriter, r *http.Request, socket string) bool {
	response, handled := dialPeer(w, r, socket)
	if !handled {
		return false
	}
	if response != nil {
		defer func() { _ = response.Body.Close() }()
		relayResponse(w, response)
	}
	return true
}

func dialPeer(w http.ResponseWriter, r *http.Request, socket string) (*http.Response, bool) {
	body, ok := readForwardBody(w, r)
	if !ok {
		return nil, true
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, peerURL+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		writeError(w, fmt.Errorf("harness: forward the request: %w", err))
		return nil, true
	}
	copyEndToEnd(request.Header, r.Header)
	request.Header.Del("Content-Length")
	request.Header.Set(httpapi.ForwardedHeader, "true")
	response, err := peerClient(socket).Do(request)
	if isGone(err) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		return nil, false
	}
	if err != nil {
		// [FAILURE-CLASS] the other Daemon may have acted on the request, so it is not marked not run.
		writeForwardFailed(w, err)
		return nil, true
	}
	if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
		_ = response.Body.Close()
		writeForwardFailed(w, fmt.Errorf("peer %s answered redirect %d", socket, response.StatusCode))
		return nil, true
	}
	return response, true
}

// passFrames passes a stream on frame by frame, until the stream or w ends.
// [CONTRACT] a stream that moves ends between two frames, so the advice that follows is read as a frame of its own.
func passFrames(w http.ResponseWriter, stream io.Reader) {
	rc := http.NewResponseController(w)
	if !flushSSE(rc) {
		return
	}
	lines := bufio.NewReader(stream)
	var frame []byte
	for {
		line, err := readBoundedLine(lines, maxSSEFrameBytes-len(frame))
		if err != nil {
			return
		}
		frame = append(frame, line...)
		if len(bytes.TrimSpace(line)) > 0 {
			continue
		}
		if !writeAndFlushSSE(w, rc, frame) {
			return
		}
		if cap(frame) > maxRetainedFrameBytes {
			frame = nil
		} else {
			frame = frame[:0]
		}
	}
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > limit {
			return nil, errors.New("harness: sse frame exceeds maximum size")
		}
		line = append(line, frag...)
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

func setWriteDeadline(rc *http.ResponseController, d time.Duration) {
	_ = rc.SetWriteDeadline(time.Now().Add(d))
}

func flushSSE(rc *http.ResponseController) bool {
	setWriteDeadline(rc, sseWriteTimeout)
	err := rc.Flush()
	_ = rc.SetWriteDeadline(time.Time{})
	return err == nil || errors.Is(err, http.ErrNotSupported)
}

func writeAndFlushSSE(w http.ResponseWriter, rc *http.ResponseController, data []byte) bool {
	setWriteDeadline(rc, sseWriteTimeout)
	if _, err := w.Write(data); err != nil {
		return false
	}
	return flushSSE(rc)
}

// peerURL is the base URL of a request to another Daemon; its host is never
// resolved.
const peerURL = "http://daemon"

// peerClient returns an HTTP client of the Daemon on socket. It keeps no
// connection, so it holds nothing of a Daemon that ends.
func peerClient(socket string) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
		},
	}
}

// isGone reports whether err says that no Daemon listens on a socket, so it
// had no request. A Daemon that is slow to answer is not gone.
func isGone(err error) bool {
	dial, ok := errors.AsType[*net.OpError](err)
	return ok && dial.Op == "dial" && !dial.Timeout()
}
