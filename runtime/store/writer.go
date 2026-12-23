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
// writes what is queued in one write.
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
	store   Records
	rec     *record.Record
	guard   func() error
	publish func(core.Event)

	mu     sync.Mutex
	failed error
	stats  WriteStats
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
		return nil, models.ErrorOf(models.CodeInvalidState, "store: the Record is stored already")
	}
	// The write does not end with ctx, so a caller that is gone already is asked
	// about here.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	startWriting(r, instance)
	return newWriter(store, r, config).begin(ctx, config)
}

// OpenWriter loads a Record from its facts and returns a Writer for it, held
// by instance, and marks the Record busy until Release. When the Record's
// last Claim names another Instance, it asks the holder check, if any, and
// then claims the Record with the next Epoch, and a Run that started and
// never ended is ended as interrupted. When instance holds the Claim already,
// it writes the Claim again, with the same Epoch. Either is written before
// OpenWriter returns, so a writer that held the Record before can no longer
// write to it, and an Instance that opens it at the same moment gets a
// conflict.
//
// It returns no Writer and no error when the host's withOnlyRunning asks for a
// Record with an open Run and this one has none.
func OpenWriter(ctx context.Context, store Records, id, instance string, options ...WriterOption) (*Writer, error) {
	config := newWriterConfig(options)
	loaded, err := load(ctx, store, id)
	if err != nil {
		return nil, err
	}
	holder, busy, running := attach(loaded.rec, instance)
	if config.onlyRunning && running == "" {
		return nil, nil
	}
	if holder.Instance != instance && config.checkHolder != nil {
		if err := config.checkHolder(ctx, holder, busy); err != nil {
			return nil, err
		}
	}
	takeOver(loaded.rec, instance, config.why(busy), running)
	w := newWriter(store, loaded.rec, config)
	w.stats.Load = loaded.took
	return w.begin(ctx, config)
}

func newWriter(store Records, r *record.Record, config writerConfig) *Writer {
	return &Writer{store: store, rec: r, guard: config.guard, publish: config.publish}
}

// begin makes the Writer's first write, which holds its Claim, and returns the
// Writer when the write landed.
func (w *Writer) begin(ctx context.Context, config writerConfig) (*Writer, error) {
	if config.idle {
		release(w.rec)
	}
	if err := w.Flush(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

// resume claims the Record again for another Run, on a Writer that released
// it and kept the Record in memory (a warm copy). It writes the Claim again
// with the same Epoch, as OpenWriter does for a Record this Instance holds,
// and marks the Record busy until Release. The write takes the next position
// only while the store's head is still the Record's, so it fails with
// ErrConflict, or ErrNotFound for a Record deleted or created again, when the
// copy is stale; the Writer has stopped then, and the Record must be opened
// again. Call Stale first to learn that without a write.
func (w *Writer) resume(ctx context.Context) error {
	if err := w.Failed(); err != nil {
		return err
	}
	reclaim(w.rec)
	return w.Flush(ctx)
}

// Stale reports whether the store holds Entries after the Record's head: some
// other Instance wrote the Record since this Writer did, so a copy of it in
// memory is out of date. A Record that was deleted returns ErrNotFound. It
// reads only what follows the head, which is nothing for a copy that is
// current. It does not check the epoch: a Record deleted and created again
// with a log shorter than the head reports a copy as current, and the next
// write fails with ErrNotFound (see resume).
func (w *Writer) Stale(ctx context.Context) (bool, error) {
	entries, err := w.store.Log(ctx, w.rec.ID(), w.rec.Head(), 1)
	if err != nil {
		return false, err
	}
	return len(entries) > 0, nil
}

// setPublisher sets the publisher, once the host knows where the Session's
// Events go. It may be called at any time: it waits for a write in progress,
// and the new publisher gets the Events of the writes after it.
func (w *Writer) setPublisher(publish func(core.Event)) {
	w.mu.Lock()
	w.publish = publish
	w.mu.Unlock()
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
