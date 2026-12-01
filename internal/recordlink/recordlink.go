// Package recordlink is where a Record hands the calls it keeps for the writer
// that stores it, so they are not part of the record package's API.
//
// A store's Writer readies a Record for its first write, claims it, takes the
// Events it queued and tells it what the store now holds, and rebuilds a
// Record from a load: calls that only a writer needs, and that a library user
// could call by mistake if they were methods of the Record. Each is a function
// value that package record sets in its init, as internal/hostlink does for the
// core. A package that uses one (store, and the tests that rebuild a Record
// from a load) asserts its type once, when it is loaded, so a drift between the
// two fails the first program that imports both instead of a write in the
// middle of a Run:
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
	// StartWriting is func(*record.Record, string): it readies a Record that
	// was never stored for its first write, with its log on, and claims it for
	// the instance as a new Session. The Record is busy until Release.
	StartWriting any
	// Attach is func(*record.Record, string) (record.Claim, bool,
	// models.RunID): it makes a loaded Record the instance's, with its log on,
	// and returns who held the Claim, whether that holder was using the
	// Session, and the Run that started and never ended.
	Attach any
	// TakeOver is func(*record.Record, string, gotato.ClaimWhy, models.RunID):
	// it claims the Record for the instance and settles what the last writer
	// left, with the Run that never ended from Attach.
	TakeOver any
	// Reclaim is func(*record.Record): the Instance that holds the Record
	// claims it again for another Run, with the same Epoch.
	Reclaim any
	// Release is func(*record.Record): it queues a session_released Event
	// when the Record is busy.
	Release any
	// TakePending is func(*record.Record) ([]record.Entry, []gotato.Event,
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
