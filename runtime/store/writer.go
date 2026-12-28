package store

import (
	"context"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// Writer writes one Record's Entries to a Store, as the Instance that holds
// the Record's Claim. Every change to the Record queues an Entry, and Flush
// writes what is queued in one write. An Event the Record is told to emit is
// written at once.
//
// A Writer is also a core.Transcript and a core.Journal: given to a live
// Session as its Transcript, it writes the Events of every step of a Run as
// they happen, so a crash loses at most the step in flight, and returns them
// numbered. Every Event it writes, a live Session's and the ones the Record
// queues itself, such as a claim or a release, is handed to the Writer's
// publisher, if it has one, once it is stored, in the order of the numbers.
//
// A Writer stops at its first failed write: a conflict means another writer
// took the Record, and any other failure leaves the outcome unknown. Every
// later Flush returns the same error, and the Record must be opened again
// from the store, which shows whether the write landed.
type Writer struct {
	store Records
	rec   *record.Record
	// instance is the Instance the Writer claims the Record for.
	instance string
	guard    func() error

	mu      sync.Mutex
	publish func(core.Event)
	failed  error
	stats   WriteStats
}

// WriteStats counts a Writer's work with its store.
type WriteStats struct {
	// Load is how long the store took to load the Record, zero for a Record
	// the Writer created.
	Load time.Duration
	// Writes is the number of writes made, and Entries the Entries in them.
	Writes  int
	Entries int
	// Elapsed is the time the writes took in all.
	Elapsed time.Duration
	// Failed says a write failed.
	Failed bool
}

// Since returns the writes counted after before, a WriteStats taken earlier
// from the same Writer. The load is not counted again.
func (s WriteStats) Since(before WriteStats) WriteStats {
	return WriteStats{
		Writes:  s.Writes - before.Writes,
		Entries: s.Entries - before.Entries,
		Elapsed: s.Elapsed - before.Elapsed,
		Failed:  s.Failed && !before.Failed,
	}
}

// CreateWriter writes r to store as a new Record, held by instance, and returns
// its Writer. The first write is r's state as a session_created Event, with the
// first Claim, so r's Messages and metadata are its starting point. The Record
// is busy until Release, unless WithIdle says nothing runs against it. It fails
// with ErrExists when the ID is taken. Any other failure of the store is a
// store_failure whose outcome is unknown (it is not NotRun): the Record may
// exist, so a caller that retries with the same ID must tolerate ErrExists.
func CreateWriter(ctx context.Context, store Records, r *record.Record, instance string, options ...WriterOption) (*Writer, error) {
	config := newWriterConfig(options)
	if r.Head() > 0 {
		return nil, models.ErrorOf(models.CodeInvalidState, "the Record is stored already")
	}
	// The write does not end with ctx, so a caller that is gone already is asked
	// about here.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w := newWriter(store, r, instance, config)
	startWriting(r, instance, w.writeNow)
	if config.idle {
		release(r)
	}
	if err := w.Flush(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

// OpenWriter loads a Record from its facts and returns a Writer for it, held
// by instance, and marks the Record busy until Release. When the Record's last
// Claim names another Instance, it claims the Record with the next Epoch, and a
// Run that started and never ended is ended as interrupted. That same write
// stores the answers for the open Run's unanswered Tool calls. No Tool is
// retried. When instance holds the Claim already, it writes the Claim again,
// with the same Epoch. OpenWriter writes the Claim before returning. The
// previous writer can no longer write, and an Instance that tries to claim
// the same Record at the same moment gets a conflict.
func OpenWriter(ctx context.Context, store Records, id, instance string, options ...WriterOption) (*Writer, error) {
	w, err := loadWriter(ctx, store, id, instance, options...)
	if err != nil {
		return nil, err
	}
	config := newWriterConfig(options)
	claim := w.claim
	if config.idle {
		claim = w.claimIdle
	}
	if err := claim(ctx, claimWhyOf(w.rec), config.publish); err != nil {
		return nil, err
	}
	return w, nil
}

// loadWriter loads a Record from its facts and returns a Writer for it that
// holds no Claim yet, so a host can look at who holds the Record and decide
// before it claims it. It has written nothing, and must not write before claim.
// It can be kept for any time or let go: whoever writes the Record meanwhile
// takes the position the claim needs, and the claim is a conflict.
func loadWriter(ctx context.Context, store Records, id, instance string, options ...WriterOption) (*Writer, error) {
	loaded, err := load(ctx, store, id)
	if err != nil {
		return nil, err
	}
	w := newWriter(store, loaded.rec, instance, newWriterConfig(options))
	w.stats.Load = loaded.took
	return w, nil
}

func newWriter(store Records, r *record.Record, instance string, config writerConfig) *Writer {
	return &Writer{store: store, rec: r, instance: instance, guard: config.guard, publish: config.publish}
}

// claimWhyOf is why an Instance that waited for nobody claims rec: its last
// holder was using it and is gone, or it was idle.
func claimWhyOf(rec *record.Record) core.ClaimWhy {
	if _, busy := rec.Holder(); busy {
		return core.ClaimWhyWriterGone
	}
	return core.ClaimWhyIdle
}

// claim claims the Record for the Writer's Instance, marks it busy until
// Release, and settles what its last writer left. From this write on, every
// Event the Writer writes goes to publish.
//
// The Writer is one that loadWriter returned, or one that released the Record
// and kept it in memory (a warm copy). The write takes the next position only
// while the store's head is still the Record's, so when another Instance wrote
// first it fails with ErrConflict, or ErrNotFound for a Record deleted or
// created again. The Writer has stopped then, and the Record must be loaded
// again. Call Stale first to learn that of a warm copy without a write.
func (w *Writer) claim(ctx context.Context, why core.ClaimWhy, publish func(core.Event)) error {
	return w.begin(ctx, publish, func() { takeOver(w.rec, w.instance, why, w.writeNow) })
}

// claimIdle is claim and Release in one write, for a change that takes no time:
// the settling of what the last writer left.
func (w *Writer) claimIdle(ctx context.Context, why core.ClaimWhy, publish func(core.Event)) error {
	return w.begin(ctx, publish, func() {
		takeOver(w.rec, w.instance, why, w.writeNow)
		release(w.rec)
	})
}

// begin writes what queue queues on the Record, and publishes to publish from
// then on.
func (w *Writer) begin(ctx context.Context, publish func(core.Event), queue func()) error {
	// The write does not end with ctx, so a caller that is gone already is asked
	// about here.
	if err := ctx.Err(); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed != nil {
		return w.failed
	}
	w.publish = publish
	queue()
	_, err := w.flushLocked(ctx)
	return err
}

// Stale reports whether the store holds Entries after the Record's head: some
// other Instance wrote the Record since this Writer did, so a copy of it in
// memory is out of date. A Record that was deleted returns ErrNotFound. It
// reads only what follows the head, which is nothing for a copy that is
// current. It does not check the epoch: a Record deleted and created again
// with a log shorter than the head reports a copy as current, and the next
// write fails with ErrNotFound (see claim).
func (w *Writer) Stale(ctx context.Context) (bool, error) {
	entries, err := w.store.Log(ctx, w.rec.ID(), w.rec.Head(), 1)
	if err != nil {
		return false, err
	}
	return len(entries) > 0, nil
}

// Capabilities implements core.Transcript: a Writer is a durable Journal over
// its Record, stores every Entry (so the body of a spilled result can be read
// back) and catches a subscriber up from the store.
func (w *Writer) Capabilities() core.Capabilities {
	return core.Capabilities{ID: w.rec.ID(), Journal: w, Durable: true, Spill: true, Events: w}
}

// Record returns the Record the Writer writes.
func (w *Writer) Record() *record.Record { return w.rec }

// ID returns the Record's ID, so a live Session takes it as its own.
func (w *Writer) ID() string { return w.rec.ID() }

// Len implements core.Transcript.
func (w *Writer) Len() int { return w.rec.Len() }

// Messages implements core.Transcript.
func (w *Writer) Messages() []models.Message { return w.rec.Messages() }

// Append implements core.Transcript. The Message is stored by the Event that
// carries it, which the Session writes next.
func (w *Writer) Append(message models.Message) error { return w.rec.Append(message) }

// Write implements core.Journal: it numbers events as the next Events of the
// Record, writes them with everything the Record had queued, hands them to the
// publisher, and returns every Event written, so the step is durable, and
// sent, when Write returns.
func (w *Writer) Write(ctx context.Context, events []core.Event) ([]core.Event, error) {
	// [CONCURRENCY] numbering and writing are one step under w.mu, so a Flush from another goroutine cannot take these events in between; the lock order is w.mu, then record.mu.
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.rec.Write(ctx, events); err != nil {
		return nil, err
	}
	return w.flushLocked(ctx)
}

// EventsAfter implements core.EventSource: the stored Events after number
// after, read again from the store, at most limit of them. A subscriber that
// fell behind catches up from it.
func (w *Writer) EventsAfter(ctx context.Context, after uint64, limit int) ([]core.Event, error) {
	return StoredEvents(ctx, w.store, w.rec.ID(), after, limit)
}

// writeTimeout bounds one write of a Writer. A write does not end with the
// caller's context: a canceled Run still writes its last steps. The service
// layer bounds the last write of a Run (its save) by the same value.
const writeTimeout = 10 * time.Second

// Flush writes the Record's queued Events, if any, in one write, and hands
// them to the publisher.
func (w *Writer) Flush(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err := w.flushLocked(ctx)
	return err
}

// writeNow is Flush for an Event of the Record that does not wait for the next
// step (record.Record.Emit). A failure stops the Writer, so the next Flush
// returns it.
func (w *Writer) writeNow(ctx context.Context) { _ = w.Flush(ctx) }

// flushLocked writes the Record's queued Events in one write and returns
// them. The caller holds w.mu. Any failure stops the Writer.
func (w *Writer) flushLocked(ctx context.Context) ([]core.Event, error) {
	if w.failed != nil {
		return nil, w.failed
	}
	entries, events, header, err := takePending(w.rec)
	if err != nil {
		w.failed = err
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	if w.guard != nil {
		if err := w.guard(); err != nil {
			w.failed = err
			return nil, err
		}
	}
	if err := w.put(ctx, entries, header); err != nil {
		w.failed = err
		return nil, err
	}
	stored(w.rec, entries[len(entries)-1].Seq)
	if w.publish != nil {
		// [CONCURRENCY] the Events are published under the lock that orders the writes, so they arrive in the order they were written.
		for _, event := range events {
			w.publish(withoutBody(event))
		}
	}
	return events, nil
}

// put makes one write and counts it: the first of a Record is a Create, and
// every later one an Append.
func (w *Writer) put(ctx context.Context, entries []record.Entry, header record.Header) error {
	// [DATA-LOSS] a write the caller canceled still lands whole, and a stalled Store cannot hold it for good.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	began := time.Now()
	var err error
	if after := entries[0].Seq - 1; after == 0 {
		err = w.store.Create(ctx, w.rec.ID(), entries, header)
	} else {
		err = w.store.Append(ctx, w.rec.ID(), after, entries, header)
	}
	w.stats.Writes++
	w.stats.Entries += len(entries)
	w.stats.Elapsed += time.Since(began)
	if err == nil {
		return nil
	}
	w.stats.Failed = true
	return codedAs(storeFailure("the store could not write the Session's Record"), err)
}

// Release writes everything queued, with a session_released Event, so the
// Session is no longer busy: another Instance may then claim it without
// waiting.
func (w *Writer) Release(ctx context.Context) error {
	release(w.rec)
	return w.Flush(ctx)
}

// Failed returns the failure that stopped the Writer, or nil while every write
// has succeeded. A Writer stops at its first failed write and refuses the
// rest, the release of the Session among them.
func (w *Writer) Failed() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failed
}

// Stats returns the Writer's work with its store so far.
func (w *Writer) Stats() WriteStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

// Writer implements these Extensions, which the compiler checks here.
var (
	_ core.EventSource = (*Writer)(nil)
	_ core.Journal     = (*Writer)(nil)
	_ core.Transcript  = (*Writer)(nil)
)
