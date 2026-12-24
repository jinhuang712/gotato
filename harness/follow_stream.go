package harness

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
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

// whyDraining is the why of the reconnect frame that ends a stream when this
// Daemon goes, as the runtime writes it for the streams it serves itself.
const whyDraining = "draining"

// following serves a Session's stream from the Instance that runs it, since
// only that one has a reply as it is written. When the Session moves or the
// proxy drains, the stream ends with a reconnect frame. One that is read here goes
// on through the drain: the runtime ends it after the last Event of its Run, with
// the same advice.
func (h *Harness) following(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.shouldFollowStream(r) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, move := context.WithCancel(r.Context())
		defer move()
		inner := r.WithContext(ctx)
		from := h.streamPlace(inner)
		if from.isHere() || !h.passStream(w, inner, from, move) {
			from = place{}
			defer h.keepInPlace(r.PathValue("id"), from, move)()
			next.ServeHTTP(w, inner)
		}
		if why := h.whyStreamEnded(r, inner, from); why != "" && isStream(w.Header()) {
			frame, err := sseFrame(contract.RuntimeFrameReconnect, reconnectAdvice{Why: why})
			if err == nil {
				writeAndFlushSSE(w, http.NewResponseController(w), frame)
			}
		}
	})
}

// reconnectAdvice is the data of a reconnect frame.
type reconnectAdvice struct {
	Why string `json:"why"`
}

func (h *Harness) shouldFollowStream(r *http.Request) bool {
	return (h.cfg.Peers != nil || h.forwards()) && !isForwarded(r) && h.streamCtx.Err() == nil
}

// streamPlace is where the Session of the stream runs now.
func (h *Harness) streamPlace(r *http.Request) place {
	if at := h.deskPlace(r); !at.isHere() {
		return at
	}
	// [LIVENESS] while the writer is unknown the stream is read here, and watchRemote moves it once it is known.
	address, err := h.remoteWriterAddress(r.Context(), r.PathValue("id"))
	if err != nil || address == "" {
		return place{}
	}
	return h.writerPlace(address)
}

// passStream passes on the stream as from serves it. It reports false when nobody
// listens there.
func (h *Harness) passStream(w http.ResponseWriter, r *http.Request, from place, move context.CancelFunc) bool {
	answer, handled := sendOn(w, r, from.streaming(), contract.MaxBodyBytes)
	if answer == nil {
		return handled
	}
	defer func() { _ = answer.Body.Close() }()
	// The drain here waits for no Run that is read elsewhere.
	defer context.AfterFunc(h.streamCtx, move)()
	defer h.keepInPlace(r.PathValue("id"), from, move)()
	passOn(w, answer)
	return true
}

// whyStreamEnded is what to tell the Client of the end of the stream that outer
// asked for and that inner read from a place: nothing when the stream ended by
// itself or the Client left.
func (h *Harness) whyStreamEnded(outer, inner *http.Request, from place) string {
	switch {
	case h.streamCtx.Err() != nil && !from.isHere():
		return whyDraining
	case inner.Context().Err() != nil && outer.Context().Err() == nil:
		return contract.WhyMoved
	}
	return ""
}

// keepInPlace has move called once the Session id runs elsewhere than at from,
// where its stream is read, until the caller calls what it returns.
func (h *Harness) keepInPlace(id string, from place, move context.CancelFunc) (stop func()) {
	leave := h.registerPeerStream(id, from.socket, move)
	if from.socket != "" || h.remoteWatch == nil {
		return leave
	}
	unwatch := h.remoteWatch.watch(id, from.address, move)
	return func() {
		unwatch()
		leave()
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

// streamPollInterval is how often a stream asks whether the writer of its Session
// moved, or 0 for never.
func (h *Harness) streamPollInterval() time.Duration {
	return max(cmp.Or(h.cfg.StreamPoll, lookEvery), 0)
}
