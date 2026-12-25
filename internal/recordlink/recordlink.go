// Package recordlink is where a Record hands the calls it keeps for the writer
// that stores it, and for the compaction that reads back what it keeps, so they
// are not part of the record package's API.
//
// A store's Writer readies a Record for its first write, claims it, takes the
// Events it queued and tells it what the store now holds, and rebuilds a
// Record from a load: calls that only a writer needs, and that a library user
// could call by mistake if they were methods of the Record. Package compaction
// reads a Record's history and the bodies of its spilled results in the same
// way. Each is a function value that package record sets in its init, as
// internal/hostlink does for the core. A package that uses one (store,
// compaction, and the tests that rebuild a Record from a load) asserts its type
// once, when it is loaded, so a drift between the two fails the first program
// that imports both instead of a write in the middle of a Run:
//
//	var fromLoaded = recordlink.FromLoaded.(func(record.Loaded) (*record.Record, error))
//
// The types are record's, and this package may not import record (record
// imports it), so each value is an any and its type is stated here, in the
// comment on it. Nothing here is a second API: a store outside this module
// cannot import an internal package. It imports the standard library only.
package recordlink

// The writer's calls. Each is nil until record is loaded, and set by its init.
var (
	// StartWriting is func(*record.Record, string, func(context.Context)): it
	// readies a Record that was never stored for its first write, with a journal,
	// and claims it for the instance as a new Session. The Record is busy until
	// Release. The function writes what the Record has queued.
	StartWriting any
	// TakeOver is func(*record.Record, string, core.ClaimWhy,
	// func(context.Context)): it claims a loaded Record, or one that its writer
	// released and kept in memory, for the instance, and settles what the last
	// writer left. The function is that of StartWriting.
	TakeOver any
	// Release is func(*record.Record): it queues a session_released Event
	// when the Record is busy.
	Release any
	// TakePending is func(*record.Record) ([]record.Entry, []core.Event,
	// record.Header, error): the Entries of the pending Events, the Events,
	// and the Header the store keeps once they are written.
	TakePending any
	// Stored is func(*record.Record, uint64): the store now holds every Entry
	// up to the Seq.
	Stored any

	// View is func([]record.Entry) (*record.Record, error): a Record rebuilt
	// from its whole log, for reading only.
	View any
	// FromLoaded is func(record.Loaded) (*record.Record, error): a Record
	// rebuilt from one load of it.
	FromLoaded any
)

// The calls of package compaction, as it reads back what a Record and its log
// keep. Each is nil until record is loaded, and set by its init.
var (
	// CommittedIn is func(entries []record.Entry, id, epoch string, end uint64)
	// ([]models.Message, error): the Messages that the Entries of a Record up
	// to the Seq hold, those it started with included, each once, without those
	// a rewind had left behind by then. A spilled result among them names that
	// Record.
	CommittedIn any
	// CachedSpill is func(*record.Record, uint64) (string, bool): the body of
	// the spilled result at the Seq, from the cache of a live Record.
	CachedSpill any
	// CacheSpill is func(*record.Record, uint64, string): it caches a body
	// read from the store, within the bytes a live Record keeps of them.
	CacheSpill any
)
