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

// recapAbout is what a Recap is about: the Segment it ends and the last Message
// that closes; or the Segments of a merge with their place in the log.
type recapAbout struct {
	segment int
	closed  models.MessageID
	merged  []int
	at      uint64
}

// is says that a and b are the same.
// [DATA-LOSS] a Recap of fewer Messages never stands for those that close.
func (a recapAbout) is(b recapAbout) bool {
	return a.segment == b.segment && a.closed == b.closed && a.at == b.at && slices.Equal(a.merged, b.merged)
}

// aboutSegment is what the Recap of request is about.
func aboutSegment(request compaction.RecapRequest) recapAbout {
	about := recapAbout{segment: request.Segment}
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
// way when it is about the same, else of a new one. The call outlives ctx, and the
// next ask or drop finds it.
func (c *recaps) ask(ctx context.Context, id string, about recapAbout, write func(context.Context) (models.Message, error)) (models.Message, error) {
	c.mu.Lock()
	// [LIVENESS] a compaction canceled before it asks starts no call that nobody drops.
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return models.Message{}, err
	}
	call := c.calls[id]
	if call == nil || !call.about.is(about) {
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

// closing is the last Message that the Recap under way for the Session id says
// closes, empty when there is none.
func (c *recaps) closing(id string) models.MessageID {
	c.mu.Lock()
	defer c.mu.Unlock()
	if call := c.calls[id]; call != nil {
		return call.about.closed
	}
	return ""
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
// compaction of the Session rec keeps, and a Cutter that has the next compaction
// close what that call is about.
func (c *recaps) carry(compactor compaction.Compactor, rec *record.Record) compaction.Compactor {
	if compactor.Recap == nil {
		return compactor
	}
	compactor.Cut = carriedCut{Cutter: cutterOf(compactor), calls: c, rec: rec}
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
	return w.calls.ask(ctx, w.rec.ID(), aboutSegment(request), func(ctx context.Context) (models.Message, error) {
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

// carriedCut is a Cutter that cuts where the Recap under way ends, if there is
// one, so the Segment that takes it closes what it tells.
type carriedCut struct {
	compaction.Cutter

	calls *recaps
	rec   *record.Record
}

// cutterOf is compactor's Cutter, or the default when it names none.
func cutterOf(compactor compaction.Compactor) compaction.Cutter {
	if compactor.Cut == nil {
		return compaction.TailBudget{}
	}
	return compactor.Cut
}

// Cut implements compaction.Cutter.
func (w carriedCut) Cut(stretch []models.Message, info compaction.CutInfo) int {
	if closed := w.calls.closing(w.rec.ID()); closed != "" {
		if i := slices.IndexFunc(stretch, func(m models.Message) bool { return m.ID == closed }); i >= 0 {
			return i + 1
		}
	}
	return w.Cutter.Cut(stretch, info)
}

var _ compaction.Cutter = carriedCut{}
var _ compaction.RecapWriter = carriedRecap{}
var _ compaction.MergeRecapWriter = carriedMerge{}
