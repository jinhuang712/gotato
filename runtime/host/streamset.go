package host

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/runtime/record"
)

// streamSet is the Session streams open for clients on this Instance.
type streamSet struct {
	// poll is how often an idle stream looks in the store for Events another
	// Instance wrote.
	poll time.Duration

	mu   sync.Mutex
	open map[*SessionStream]struct{}
	// over says the drain is over, so a new stream ends at once.
	over bool
}

// add registers a stream that is opening, before it reads the Record.
func (s *streamSet) add(stream *SessionStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[*SessionStream]struct{}{}
	}
	s.open[stream] = struct{}{}
}

func (s *streamSet) drop(stream *SessionStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, stream)
}

// start starts a stream that has read its Record's epoch. changed says this
// Instance did something to the Record while the stream read it, and over that
// the drain is over.
func (s *streamSet) start(stream *SessionStream) (changed, over bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream.started = true
	return stream.changed, s.over
}

// ofOtherEpochs returns the started streams of a Session whose epoch is not
// epoch, and tells those still opening that the Record may have changed.
func (s *streamSet) ofOtherEpochs(sessionID, epoch string) []*SessionStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	var others []*SessionStream
	for stream := range s.open {
		switch {
		case stream.sessionID != sessionID:
		case !stream.started:
			stream.changed = true
		case stream.RecordEpoch != epoch:
			others = append(others, stream)
		}
	}
	return others
}

// finish says the drain is over, and returns the started streams. One still
// opening sees it when it starts.
func (s *streamSet) finish() []*SessionStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.over = true
	started := make([]*SessionStream, 0, len(s.open))
	for stream := range s.open {
		if stream.started {
			started = append(started, stream)
		}
	}
	return started
}

// startStream starts the stream, unless its Record was replaced while it
// opened, and ends the open streams of a Record this one shows to be replaced.
func (r *Runner) startStream(ctx context.Context, stream *SessionStream) error {
	changed, over := r.streams.start(stream)
	if changed {
		if err := r.sameEpoch(ctx, stream.sessionID, stream.RecordEpoch); err != nil {
			_ = stream.Close()
			return err
		}
	}
	r.endOutdated(ctx, stream.sessionID, stream.RecordEpoch)
	if over {
		stream.endWith(NewReconnect(reconnectWhyDraining))
	}
	return nil
}

// endOutdated ends the Session streams of a Session whose Record is gone or was
// replaced. This Instance calls it when it has opened, created or streamed the
// Record of epoch, or deleted the Session ("").
//
// A stream of another epoch may be of an older Record or of a newer one, which
// another Instance created since, so the store is asked, once and only when
// there is such a stream: an epoch never comes back, so its answer is right
// whenever it is asked. When the store cannot say, the streams stay, and the
// checks of each stream itself end it.
func (r *Runner) endOutdated(ctx context.Context, sessionID, epoch string) {
	others := r.streams.ofOtherEpochs(sessionID, epoch)
	if len(others) == 0 {
		return
	}
	// The caller's own work is done, so the streams end though it is gone.
	ctx, cancel := persistContext(ctx)
	defer cancel()
	now, err := r.store.Records.Load(ctx, sessionID)
	switch {
	case errors.Is(err, record.ErrNotFound):
		for _, stream := range others {
			stream.failWith(record.ErrNotFound)
		}
	case err == nil:
		for _, stream := range others {
			if stream.RecordEpoch != now.Header.Epoch {
				stream.failWith(recordReplaced(now))
			}
		}
	}
}

// endStreams ends every Session stream with the advice to reconnect, once the
// drain is over: the Runs are saved and released, so the clients come back to
// a Session that no Instance is using.
func (r *Runner) endStreams() {
	for _, stream := range r.streams.finish() {
		stream.endWith(NewReconnect(reconnectWhyDraining))
	}
}
