package host

import (
	"context"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
)

// defaultStreamPoll is how often an idle Session stream looks in the store for
// Events that another Instance wrote.
const defaultStreamPoll = time.Second

// reconnectBase and reconnectJitter set how long a caller waits before it
// reconnects: the jitter keeps the callers of one Instance from all coming
// back at the same instant.
const (
	reconnectBase   = 500 * time.Millisecond
	reconnectJitter = time.Second
)

// NewReconnect returns the advice a stream that ends gives its client: to
// reconnect, through the load balancer to any Instance, after a wait of half a
// second to one and a half seconds, spread at random. why names the reason,
// such as "draining".
func NewReconnect(why string) *Reconnect {
	wait := reconnectBase + rand.N(reconnectJitter)
	return &Reconnect{RetryAfterMS: wait.Milliseconds(), Why: why}
}

// StreamFrom says where a client's Session stream starts.
type StreamFrom struct {
	// After is the number of the last stored Event the client saw. 0 starts
	// at the Session's first Event.
	After uint64
	// RecordEpoch is the epoch of the Record the client saw it in. Empty
	// skips the check, for a client that has not learned it yet.
	RecordEpoch string
}

// SessionStream is a Session's stream opened for a client: the stored Events
// after a number, read from the Record, and then the live ones, across Runs,
// on whichever Instance it is opened. Deltas are live only: a reconnect does
// not repeat those sent before it, and the finished Message holds their text.
//
// A stream is bound to the Record it opened, the one RecordEpoch names: it
// reads that Record's Feed, and every read of the store that returns Events is
// checked against the epoch before they are delivered. So it never delivers an
// Event of a Record created again under the same ID; it ends with
// ErrCannotResume or record.ErrNotFound instead (see StreamSession for when).
type SessionStream struct {
	// RecordEpoch is the Record's epoch, for the client to keep and send back.
	RecordEpoch string
	// Head is the number of the Session's last stored Event when the stream
	// opened.
	Head uint64

	sessionID string
	sub       core.Subscription
	// leave gives the Record's Feed back and takes the stream off the streams
	// open here, once.
	leave func()

	// started and changed are guarded by the streamSet's mu. A stream is
	// registered before it reads the Record, so what this Instance does to the
	// Record meanwhile reaches it: changed then has it look again.
	started, changed bool

	mu      sync.Mutex
	ended   *Reconnect
	failure error
}

// Next implements core.Subscription. A stream that was cut, because its
// Record was deleted or created again, returns that error from then on, and no
// Event after the cut, not even one already queued.
func (s *SessionStream) Next(ctx context.Context) (core.Event, error) {
	if failure := s.failed(); failure != nil {
		return nil, failure
	}
	event, err := s.sub.Next(ctx)
	if err != nil && ctx.Err() == nil {
		s.leave()
	}
	if failure := s.failed(); failure != nil {
		return nil, failure
	}
	return event, err
}

// Close implements core.Subscription.
func (s *SessionStream) Close() error {
	defer s.leave()
	return s.sub.Close()
}

// End implements core.Subscription.
func (s *SessionStream) End() { s.sub.End() }

func (s *SessionStream) failed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failure
}

// failWith cuts the stream with err at once: what is queued, and what a
// catch-up under way has read, is dropped, and Next returns err.
func (s *SessionStream) failWith(err error) {
	s.mu.Lock()
	if s.failure == nil {
		s.failure = err
	}
	s.mu.Unlock()
	_ = s.Close()
}

// Reconnect returns the advice to reconnect when the stream ended for a reason
// that a reconnect cures, such as a drain, and nil otherwise, including while
// the stream goes on. Read it after Next returned io.EOF.
func (s *SessionStream) Reconnect() *Reconnect {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

// endWith ends the stream after what is queued for it, with the advice.
func (s *SessionStream) endWith(hint *Reconnect) {
	s.mu.Lock()
	if s.ended == nil {
		s.ended = hint
	}
	s.mu.Unlock()
	s.End()
}

// StreamSession opens a Session's stream for a client that reconnects, on any
// Instance. It starts after from.After, like a Subscription's SubscribeAfter, and first
// checks that the position still means what the client thinks: the Session
// must exist (record.ErrNotFound), and the client's epoch and number must be
// the Record's (ErrCannotResume). An idle stream looks in the store for Events
// that another Instance writes, every Config.StreamPoll.
//
// The stream follows the Record it opened, and no other. When the Session is
// deleted, or deleted and created again, the stream delivers none of the new
// Record's Events, and ends with record.ErrNotFound or ErrCannotResume:
//   - at once, when this Instance deletes the Session, opens or creates a
//     Record of it with another epoch, or opens a stream on one; a stream
//     still opening at that moment reads the epoch again before it starts;
//   - otherwise, when a look finds the Record gone, or a read of the store
//     returns Events of another epoch. An old stream on an Instance that does
//     none of the above stays open, and delivers nothing, until the new
//     Record has more Events than the stream has seen.
//
// When the Instance's drain is over, the stream ends after the Events already
// stored, and Reconnect says to come back.
func (r *Runner) StreamSession(ctx context.Context, sessionID string, from StreamFrom) (*SessionStream, error) {
	stream := &SessionStream{sessionID: sessionID}
	r.streams.add(stream)
	loaded, err := r.loadForStream(ctx, sessionID, from)
	if err != nil {
		r.streams.drop(stream)
		return nil, err
	}
	epoch := loaded.Header.Epoch
	feed := r.feeds.use(feedKey{sessionID, epoch}, "")
	stream.leave = sync.OnceFunc(func() {
		feed.done()
		r.streams.drop(stream)
	})
	options := []core.SubscribeOption{core.SubscribeAfter(from.After), subscribeVerify(r.epochVerifier(sessionID, epoch))}
	if r.streams.poll > 0 {
		options = append(options, core.SubscribeTail(r.streams.poll))
	}
	stream.sub, err = feed.Subscribe(ctx, options...)
	if err != nil {
		stream.leave()
		return nil, err
	}
	stream.RecordEpoch, stream.Head = epoch, loaded.Seq
	if err := r.startStream(ctx, stream); err != nil {
		return nil, err
	}
	return stream, nil
}

// cannotResume builds the error of a position that cannot be resumed, with the
// Record's epoch and last number for the client to start over from.
func cannotResume(why, epoch string, head uint64) error {
	err := errorOf(CodeCannotResume, "host: the stream cannot resume: "+why)
	err.Cause = ErrCannotResume
	err.Details = map[string]string{"record_epoch": epoch, "head": strconv.FormatUint(head, 10)}
	return err
}

// Reconnect tells a caller to send its next request for the Session through
// the load balancer, to any Instance, after waiting RetryAfterMS. When the
// Run has a RunID, its prompt is saved, and the caller continues the Session;
// otherwise nothing ran, and the caller sends the request again.
type Reconnect struct {
	RetryAfterMS int64 `json:"retry_after_ms"`
	// Why names the reason, such as "draining".
	Why string `json:"why,omitempty"`
}

// SessionStream implements this interface, which the compiler checks here.
var _ core.Subscription = (*SessionStream)(nil)
