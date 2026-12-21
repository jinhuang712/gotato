package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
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

// WriterOption configures CreateWriter and OpenWriter.
type WriterOption func(*writerConfig)

type writerConfig struct {
	guard       func() error
	holder      func(ctx context.Context, holder record.Claim, busy bool) error
	publish     func(core.Event)
	waited      bool
	idle        bool
	onlyRunning bool
}

// WithIdle tells CreateWriter or OpenWriter that nothing runs against the
// Record: it writes the Record's release in the same write as its Claim, so
// another Instance may claim it at once. Without it, a Record is busy until
// Release.
//
// It is for hosts that run Sessions on many Instances.
func WithIdle() WriterOption {
	return func(c *writerConfig) { c.idle = true }
}

// withPublisher has the Writer hand every Event it writes to publish, in the
// order of their numbers, once its write has succeeded: what CreateWriter,
// OpenWriter, Flush and Release write, and what a live Session writes through
// Write, so publish is the one sender of the Record's Events on this Instance.
// Write, Flush, Release and OpenWriter call publish under the Writer's lock,
// which orders their writes; CreateWriter calls it after the write, before it
// returns the Writer. publish must not block, or call back into the Writer.
//
// It is for hosts that run Sessions on many Instances.
func withPublisher(publish func(core.Event)) WriterOption {
	return func(c *writerConfig) { c.publish = publish }
}

// withWaited tells OpenWriter that the caller waited for the Record's Writer to
// finish before it opened the Record, so the Claim says so.
//
// It is for hosts that run Sessions on many Instances.
func withWaited() WriterOption {
	return func(c *writerConfig) { c.waited = true }
}

// withGuard runs guard before every write. When it fails, the write is not
// made and the Writer stops: an Instance whose Liveness row may have expired
// must not write, since another Instance may hold the Record by now.
//
// It is for hosts that run Sessions on many Instances.
func withGuard(guard func() error) WriterOption {
	return func(c *writerConfig) { c.guard = guard }
}

// withHolderCheck has OpenWriter ask check before it claims a Record that
// another Instance holds, with that Claim and whether the holder is using the
// Session (busy, or a Run not ended). When check fails, OpenWriter returns its
// error and writes nothing.
//
// It is for hosts that run Sessions on many Instances.
func withHolderCheck(check func(ctx context.Context, holder record.Claim, busy bool) error) WriterOption {
	return func(c *writerConfig) { c.holder = check }
}

// withOnlyRunning tells OpenWriter to return (nil, nil) without writing
// anything when the loaded Record has no open Run.
//
// It is for hosts that settle a crashed Instance's Session without starting
// a new Run.
func withOnlyRunning() WriterOption {
	return func(c *writerConfig) { c.onlyRunning = true }
}

func newWriterConfig(options []WriterOption) writerConfig {
	var config writerConfig
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	return config
}

// WriteStats counts a Writer's work with its store: Load is how long the load
// that opened it took, which is set once; the other fields count every write
// since.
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

// CreateWriter writes r to store as a new Record, held by instance, and returns its
// Writer. The first write is r's state as a session_created Event, with the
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
	startWriting(r, instance)
	if config.idle {
		// WithIdle: nothing runs against the Record, so its release is queued with its first Claim.
		release(r)
	}
	entries, events, header, err := takePending(r)
	if err != nil {
		return nil, storeFailure(err)
	}
	w := &Writer{store: store, rec: r, guard: config.guard, publish: config.publish}
	if w.guard != nil {
		if err := w.guard(); err != nil {
			return nil, err
		}
	}
	began := time.Now()
	err = store.Create(ctx, r.ID(), entries, header)
	w.count(entries, time.Since(began), err)
	if err != nil {
		return nil, classifyStore(err, false)
	}
	stored(r, entries[len(entries)-1].Seq)
	w.send(events)
	return w, nil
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
func OpenWriter(ctx context.Context, store Records, id, instance string, options ...WriterOption) (*Writer, error) {
	config := newWriterConfig(options)
	began := time.Now()
	loaded, err := store.Load(ctx, id)
	loadTime := time.Since(began)
	if err != nil {
		return nil, classifyStore(err, true)
	}
	r, err := fromLoaded(loaded)
	if err != nil {
		return nil, err
	}
	holder, busy, running := attach(r, instance)
	if config.onlyRunning && running == "" {
		return nil, nil
	}
	if holder.Instance != instance && config.holder != nil {
		if err := config.holder(ctx, holder, busy); err != nil {
			return nil, err
		}
	}
	why := core.ClaimWhyIdle
	switch {
	case config.waited:
		why = core.ClaimWhyWaited
	case busy:
		why = core.ClaimWhyWriterGone
	}
	takeOver(r, instance, why, running)
	if config.idle {
		// WithIdle: nothing runs against the Record, so its release is queued with the Claim.
		release(r)
	}
	w := &Writer{store: store, rec: r, guard: config.guard, publish: config.publish}
	w.stats.Load = loadTime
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

// Open loads a Record from its facts since the last Checkpoint, for reading
// only: everything a Run needs, with the Run records since that Checkpoint and
// none of its log Entries.
func Open(ctx context.Context, store Records, id string) (*record.Record, error) {
	loaded, err := store.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	return fromLoaded(loaded)
}

// View loads a Record from its whole log, for reading only: its facts, every
// Run record, and its Events.
func View(ctx context.Context, store Records, id string) (*record.Record, error) {
	entries, err := store.Log(ctx, id, 0, 0)
	if err != nil {
		return nil, err
	}
	return viewRecord(entries)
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
// back), catches a subscriber up from the store and restores the loaded Tools.
func (w *Writer) Capabilities() core.Capabilities {
	return core.Capabilities{ID: w.rec.ID(), Journal: w, Durable: true, Spill: true, Events: w, Loaded: w}
}

// Record returns the Record the Writer writes.
func (w *Writer) Record() *record.Record { return w.rec }

// ID returns the Record's ID, so a live Session takes it as its own.
func (w *Writer) ID() string { return w.rec.ID() }

// Len implements core.Transcript.
func (w *Writer) Len() int { return w.rec.Len() }

// LoadedTools implements core.LoadedToolSource over the Record.
func (w *Writer) LoadedTools() []string { return w.rec.LoadedTools() }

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

// StoredEvents reads a Record's stored Events after number after from store,
// in order, as typed Events: at most limit of them, or all when limit is 0 or
// less. A tool_result_spilled Event comes without its body, as a subscriber
// sees it: read_result reads the body.
func StoredEvents(ctx context.Context, store Records, id string, after uint64, limit int) ([]core.Event, error) {
	entries, err := store.Log(ctx, id, after, limit)
	if err != nil {
		return nil, err
	}
	events := make([]core.Event, 0, len(entries))
	for _, entry := range entries {
		event, err := entry.Event(models.SessionID(id))
		if err != nil {
			return nil, err
		}
		events = append(events, withoutBody(event))
	}
	return events, nil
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

func (w *Writer) send(events []core.Event) {
	w.mu.Lock()
	publish := w.publish
	w.mu.Unlock()
	if publish == nil {
		return
	}
	for _, event := range events {
		publish(withoutBody(event))
	}
}

// flushLocked writes the Record's queued Events in one write and returns
// them. It hands them to the publisher before the caller lets go of w.mu, the
// lock that orders writes, so Events are published in the order they were
// written.
func (w *Writer) flushLocked(ctx context.Context) ([]core.Event, error) {
	// [DATA-LOSS] a write the caller canceled still lands whole, and a stalled Store cannot hold it for good.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if w.failed != nil {
		return nil, w.failed
	}
	entries, events, header, err := takePending(w.rec)
	if err != nil {
		w.failed = storeFailure(err)
		return nil, w.failed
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
	if err := w.appendEntries(ctx, entries, header); err != nil {
		w.failed = err
		return nil, err
	}
	stored(w.rec, entries[len(entries)-1].Seq)
	if w.publish != nil {
		for _, event := range events {
			w.publish(withoutBody(event))
		}
	}
	return events, nil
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

// Stats returns the Writer's work with its store so far.
func (w *Writer) Stats() WriteStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

func (w *Writer) count(entries []record.Entry, elapsed time.Duration, err error) {
	w.stats.Writes++
	w.stats.Entries += len(entries)
	w.stats.Elapsed += elapsed
	w.stats.Failed = w.stats.Failed || err != nil
}

// storeFailure reports a write that failed for another reason than a
// conflict, keeping the store's error as its cause.
func storeFailure(err error) error {
	failure := models.ErrorOf(models.CodeStoreFailure, "the store could not write the Session's Record")
	failure.Operation, failure.Cause = "store.Writer", err
	return failure
}

// classifyStore gives the error of a store call that opens or creates a
// Record the code flush gives a failed write: store_failure, retryable, with
// the store's error as its cause. An error that has a code already (ErrExists,
// ErrNotFound, ErrConflict, ErrInvalidID) and the caller's own cancellation
// pass as they are. notRun says that the call changed nothing, as a read does;
// a Create that failed may have written the Record, so its outcome is unknown.
func classifyStore(err error, notRun bool) error {
	var coded *models.RuntimeError
	if errors.As(err, &coded) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	failure := models.ErrorOf(models.CodeStoreFailure, "the store could not read or create the Session's Record")
	failure.Operation, failure.Cause, failure.NotRun = "store.Writer", err, notRun
	return failure
}

// Writer implements these Extensions, which the compiler checks here.
var _ core.EventSource = (*Writer)(nil)
var _ core.Journal = (*Writer)(nil)
var _ core.LoadedToolSource = (*Writer)(nil)
var _ core.Transcript = (*Writer)(nil)
