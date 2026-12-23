package host

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
)

// recaps keeps the Recap under way of each Session apart from the compaction
// that asked for it. A message cancels a compaction between two Runs, and its
// Run compacts first: the Run then goes on with the Recap half written, so the
// person waits for the rest of it and it is paid for once.
type recaps struct {
	mu    sync.Mutex
	calls map[string]*recapCall
	// users counts who uses each Session or waits for it: a Run that comes may
	// want the call, so drop leaves it.
	users map[string]int
}

// recapCall is one call of a RecapWriter. answer and err are read once done is
// closed.
type recapCall struct {
	about  recapAbout
	cancel context.CancelFunc
	done   chan struct{}
	answer models.Message
	err    error
}

// recapAbout is what a Recap is about: the Segment it ends, the last Message
// that closes and the Messages since the last Checkpoint, which the writer was
// shown; or the Segments of a merge with their place in the log.
type recapAbout struct {
	segment int
	shown   []models.MessageID
	closed  models.MessageID
	merged  []int
	at      uint64
}

// serves says that a Recap about a can end what b asks for: the writer was
// shown all that b closes, and the Session has not gone back since.
func (a recapAbout) serves(b recapAbout) bool {
	if a.segment != b.segment || !slices.Equal(a.merged, b.merged) || a.at != b.at {
		return false
	}
	if len(a.merged) > 0 {
		return true
	}
	// [DATA-LOSS] a Recap written before later Messages never stands for them.
	return len(a.shown) > 0 && slices.Contains(a.shown, b.closed) && slices.Contains(b.shown, a.shown[len(a.shown)-1])
}

// aboutSegment is what the Recap of request is about, in a Session with the
// Messages stretch since its last Checkpoint.
func aboutSegment(request compaction.RecapRequest, stretch []models.Message) recapAbout {
	about := recapAbout{segment: request.Segment}
	for _, message := range stretch {
		about.shown = append(about.shown, message.ID)
	}
	if n := len(request.Closed); n > 0 {
		about.closed = request.Closed[n-1].ID
	}
	return about
}

// aboutMerge is what the Recap of a merge is about.
func aboutMerge(segments []core.Segment) recapAbout {
	var about recapAbout
	for _, segment := range segments {
		about.merged = append(about.merged, segment.Number)
		about.at = segment.Source.ToNumber
	}
	return about
}

// ask returns the answer of write for the Session id: that of the call under
// way when it serves about, else of a new one. The call outlives ctx, and the
// next ask or drop finds it.
func (c *recaps) ask(ctx context.Context, id string, about recapAbout, write func(context.Context) (models.Message, error)) (models.Message, error) {
	c.mu.Lock()
	// [LIVENESS] a compaction canceled before it asks starts no call that nobody drops.
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return models.Message{}, err
	}
	call := c.calls[id]
	if call == nil || !call.about.serves(about) {
		if call != nil {
			call.cancel()
		}
		callCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		call = &recapCall{about: about, cancel: cancel, done: make(chan struct{})}
		if c.calls == nil {
			c.calls = map[string]*recapCall{}
		}
		c.calls[id] = call
		go call.run(callCtx, write)
	}
	c.mu.Unlock()
	select {
	case <-call.done:
	case <-ctx.Done():
		return models.Message{}, ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls[id] == call {
		delete(c.calls, id)
	}
	return call.answer, call.err
}

// run makes the call.
func (c *recapCall) run(ctx context.Context, write func(context.Context) (models.Message, error)) {
	defer close(c.done)
	defer c.cancel()
	defer func() {
		// [LIVENESS] a writer that panics costs its Recap, and not the process.
		if v := recover(); v != nil {
			c.err = fmt.Errorf("host: the RecapWriter panicked: %v", v)
		}
	}()
	c.answer, c.err = write(ctx)
}

// use counts a user of the Session id until the returned func is called.
func (c *recaps) use(id string) (done func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.users == nil {
		c.users = map[string]int{}
	}
	c.users[id]++
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.users[id]--
		if c.users[id] == 0 {
			delete(c.users, id)
		}
	}
}

// drop ends the Session's call, for which no compaction is due, unless somebody
// uses the Session: that one drops it in turn.
func (c *recaps) drop(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if call := c.calls[id]; call != nil && c.users[id] == 0 {
		call.cancel()
		delete(c.calls, id)
	}
}

// carry returns compactor with a Recap writer whose call outlives a canceled
// compaction of the Session rec keeps.
func (c *recaps) carry(compactor compaction.Compactor, rec *record.Record) compaction.Compactor {
	if compactor.Recap == nil {
		return compactor
	}
	carried := carriedRecap{RecapWriter: compactor.Recap, calls: c, rec: rec}
	compactor.Recap = carried
	if merger, ok := carried.RecapWriter.(compaction.MergeRecapWriter); ok {
		compactor.Recap = carriedMerge{carriedRecap: carried, merger: merger}
	}
	return compactor
}

// carriedRecap is a RecapWriter that asks through a recaps.
type carriedRecap struct {
	compaction.RecapWriter

	calls *recaps
	rec   *record.Record
}

// WriteRecap implements compaction.RecapWriter.
func (w carriedRecap) WriteRecap(ctx context.Context, request compaction.RecapRequest) (models.Message, error) {
	return w.calls.ask(ctx, w.rec.ID(), aboutSegment(request, w.rec.Tail()), func(ctx context.Context) (models.Message, error) {
		return w.RecapWriter.WriteRecap(ctx, request)
	})
}

// carriedMerge is a carriedRecap whose writer also writes the Recap of a merge.
type carriedMerge struct {
	carriedRecap

	merger compaction.MergeRecapWriter
}

// WriteMergeRecap implements compaction.MergeRecapWriter.
func (w carriedMerge) WriteMergeRecap(ctx context.Context, request compaction.MergeRequest) (models.Message, error) {
	return w.calls.ask(ctx, w.rec.ID(), aboutMerge(request.Segments), func(ctx context.Context) (models.Message, error) {
		return w.merger.WriteMergeRecap(ctx, request)
	})
}

var _ compaction.RecapWriter = carriedRecap{}
var _ compaction.MergeRecapWriter = carriedMerge{}
