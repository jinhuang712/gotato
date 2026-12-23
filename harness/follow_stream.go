package harness

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// openStream is a Session's stream open for a Client: where it is read, a
// socket or "" for here, and what ends it so that the Client opens it again.
type openStream struct {
	session string
	source  string
	move    context.CancelFunc
}

type streamTarget struct {
	id, socket, remote string
	move               context.CancelFunc
}

type streamOrigin uint8

const (
	streamLocal streamOrigin = iota
	streamForwarded
)

// following serves a Session's stream from the Instance that runs it, since
// only that one has a reply as it is written. When the Session moves or the
// proxy drains, the stream ends with a reconnect frame.
func (h *Harness) following(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.shouldFollowStream(r) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, move := context.WithCancel(r.Context())
		defer move()
		defer context.AfterFunc(h.streamCtx, move)()
		target := h.resolveStreamTarget(ctx, r, move)
		origin := h.serveFollowedStream(w, r.WithContext(ctx), target, next)
		h.writeStreamEndAdvice(w, r, ctx, origin)
	})
}

func (h *Harness) shouldFollowStream(r *http.Request) bool {
	return (h.cfg.Peers != nil || h.canForwardAny()) && !isForwarded(r) && h.streamCtx.Err() == nil
}

func (h *Harness) resolveStreamTarget(ctx context.Context, r *http.Request, move context.CancelFunc) streamTarget {
	id := r.PathValue("id")
	socket := h.elsewhere(r)
	remote := ""
	if socket == "" {
		// [LIVENESS] while the writer is unknown the stream is read here, and watchRemote moves it once it is known.
		remote, _ = h.remoteWriterAddress(ctx, id)
	}
	return streamTarget{id: id, socket: socket, remote: remote, move: move}
}

func (h *Harness) serveFollowedStream(w http.ResponseWriter, r *http.Request, target streamTarget, next http.Handler) streamOrigin {
	if target.socket != "" && h.servePeerStream(w, r, target) {
		return streamForwarded
	}
	if target.remote != "" && h.serveRemoteStream(w, r, target) {
		return streamForwarded
	}
	defer h.registerPeerStream(target.id, "", target.move)()
	defer h.watchRemote(target.id, "", target.move)()
	next.ServeHTTP(w, r)
	return streamLocal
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

func (h *Harness) serveRemoteStream(w http.ResponseWriter, r *http.Request, target streamTarget) bool {
	resp, handled := h.dialForwardHTTP(w, r, target.remote, forwardStream)
	if !handled {
		return false
	}
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
		defer h.registerPeerStream(target.id, "", target.move)()
		defer h.watchRemote(target.id, target.remote, target.move)()
		relayResponse(w, resp)
	}
	return true
}

func (h *Harness) writeStreamEndAdvice(w http.ResponseWriter, r *http.Request, ctx context.Context, origin streamOrigin) {
	if !strings.HasPrefix(w.Header().Get("Content-Type"), eventStream) {
		return
	}
	rc := http.NewResponseController(w)
	setWriteDeadline(rc, sseWriteTimeout)
	if h.streamCtx.Err() != nil {
		if origin == streamForwarded {
			_, _ = fmt.Fprint(w, "event: reconnect\ndata: {\"why\":\"draining\"}\n\n")
			_ = rc.Flush()
		}
		return
	}
	if ctx.Err() != nil && r.Context().Err() == nil {
		_, _ = fmt.Fprintf(w, "event: %s\ndata: {\"why\":%q}\n\n", contract.RuntimeFrameReconnect, contract.WhyMoved)
		_ = rc.Flush()
	}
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

// streamPollInterval returns how often an open remote stream checks whether
// the Session's writer moved. A negative StreamPoll disables polling (0).
func (h *Harness) streamPollInterval() time.Duration {
	if h.cfg.StreamPoll < 0 {
		return 0
	}
	if h.cfg.StreamPoll > 0 {
		return h.cfg.StreamPoll
	}
	return lookEvery
}

// watchRemote subscribes a stream viewer to the shared per-Session remote
// ownership poller, returning an unsubscribe callback.
func (h *Harness) watchRemote(id, source string, move context.CancelFunc) func() {
	if h.remoteWatch == nil {
		return func() {}
	}
	return h.remoteWatch.watch(id, source, move)
}
