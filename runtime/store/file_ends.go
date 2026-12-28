package store

import (
	"maps"
	"sync"

	"github.com/jinhuang712/gotato/runtime/record"
)

// lastWrites holds the last write that a FileStore saw of each Record, so that
// an Append and a look past the end need no list of the Record's writes, and a
// listing reads only the Records that were written since. Its zero value is
// ready to use.
//
// [LIMITATION] an ID whose Record another process deleted stays until the next List; that is about a kilobyte for each, and dropping any is safe.
type lastWrites struct {
	mu   sync.Mutex
	byID map[string]lastWrite
}

func (w *lastWrites) of(id string) lastWrite {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.byID[id]
}

func (w *lastWrites) keep(id string, last lastWrite) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.byID == nil {
		w.byID = map[string]lastWrite{}
	}
	if seen := w.byID[id]; seen.log == last.log {
		// [CONCURRENCY] a slow read can end after a later write was seen, and a log only grows, so the later one stays.
		if seen.last > last.last {
			return
		}
		// A Log sees no Info, and this is the same write, so what is known of it stays.
		if seen.last == last.last && last.info == nil {
			return
		}
	}
	w.byID[id] = last
}

func (w *lastWrites) drop(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.byID, id)
}

// dropOthers drops every Record whose ID is not in ids.
func (w *lastWrites) dropOthers(ids map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	maps.DeleteFunc(w.byID, func(id string, _ lastWrite) bool { return !ids[id] })
}

// lastWrite is what this process last saw of a Record's last write: the log it
// is in and its first and last position. It is trusted only while its file is
// still in the log. A Record deleted and created again has another epoch, so
// another log, and never shares a lastWrite with the old one. The zero value is
// of a Record this process saw nothing of.
type lastWrite struct {
	log         recordLog
	first, last uint64
	// info is the Record's Info as of the write, and nil when this process did
	// not see it.
	info *record.Info
}

// lastOf is batch as the last write of log.
func lastOf(log recordLog, batch fileBatch) lastWrite {
	info := cloneInfo(batch.Header.Info)
	return lastWrite{log: log, first: batch.first(), last: batch.last(), info: &info}
}

// current returns the Record's Info when it is known and nothing was written
// since.
func (l lastWrite) current() (info record.Info, ok bool) {
	if l.info == nil || !l.endsAt(l.last) {
		return record.Info{}, false
	}
	return cloneInfo(*l.info), true
}

// stands reports whether the write is still in its log.
func (l lastWrite) stands() bool {
	there, err := l.log.has(l.first)
	return err == nil && there
}

// endsAt reports whether position after is the end of the log: after is where
// this write ends, and the write that would follow, which begins right after
// it, is not there. It is false when that is not known.
func (l lastWrite) endsAt(after uint64) bool {
	if l.last == 0 || l.last != after {
		return false
	}
	if follows, err := l.log.has(after + 1); err != nil || follows {
		return false
	}
	// [DATA-LOSS] the last write must still be there after the look, or the Record was deleted, and an empty answer would hide it.
	return l.stands()
}
