package store

import (
	"errors"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/runtime/record"
)

// loadsRoom is how many bytes of Entries a FileStore keeps of the Records it
// loaded, beside those of the last one. A Context of 200,000 tokens is about one
// MB, so it holds the Sessions that a person goes between.
const loadsRoom = 8 << 20

// entryRoom is about what an Entry takes beside its Data.
const entryRoom = 128

// lastLoads holds what a FileStore read of the Records it loaded last, so that a
// Load reads only the writes that came since. A Record has a file for each write,
// and a prompt loads it several times. Its zero value is ready to use.
type lastLoads struct {
	mu sync.Mutex
	// kept is in the order of use, the last one at the end.
	kept []lastLoad
}

// load returns the Record under id as it is now: read on from its last load, or
// by whole, which reads all of it, when that cannot be.
func (l *lastLoads) load(id string, whole func() (lastLoad, error)) (record.Loaded, error) {
	kept, ok := l.of(id)
	if ok {
		kept, ok = kept.now()
	}
	if !ok {
		l.drop(id)
		var err error
		if kept, err = whole(); err != nil {
			return record.Loaded{}, err
		}
	}
	l.keep(kept)
	return kept.copied(), nil
}

func (l *lastLoads) of(id string) (lastLoad, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := l.find(id)
	if i < 0 {
		return lastLoad{}, false
	}
	return l.kept[i], true
}

func (l *lastLoads) find(id string) int {
	return slices.IndexFunc(l.kept, func(k lastLoad) bool { return k.id == id })
}

// keep makes load the one used last, and drops those used longest ago that have
// no room beside it.
func (l *lastLoads) keep(load lastLoad) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := l.find(load.id); i >= 0 {
		// [CONCURRENCY] a slow read can end after a later write was seen, and a log only grows, so the later one stays.
		if seen := l.kept[i]; seen.end.log == load.end.log && seen.end.last > load.end.last {
			load = seen
		}
		l.kept = slices.Delete(l.kept, i, i+1)
	}
	room := loadsRoom
	from := len(l.kept)
	for from > 0 && l.kept[from-1].bytes <= room {
		from--
		room -= l.kept[from].bytes
	}
	l.kept = append(slices.Delete(l.kept, 0, from), load)
}

func (l *lastLoads) drop(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kept = slices.DeleteFunc(l.kept, func(k lastLoad) bool { return k.id == id })
}

// lastLoad is a Record as it was loaded: what Load returns of it, and the write
// it ends with. Nothing in it changes once it is made.
type lastLoad struct {
	id     string
	loaded record.Loaded
	end    lastWrite
	bytes  int
}

// loadOf is the Record under id of entries, which end with the write end and
// hold at least its last Checkpoint and the closed Segments before that.
func loadOf(id string, entries []record.Entry, header record.Header, end lastWrite) lastLoad {
	facts, segments := loadedFrom(entries)
	load := lastLoad{id: id, end: end, loaded: record.Loaded{Entries: facts, Segments: segments, Seq: end.last, Header: header}}
	for _, entries := range [][]record.Entry{facts, segments} {
		for _, entry := range entries {
			load.bytes += entryRoom + len(entry.Data)
		}
	}
	return load
}

// copied is what the caller of Load gets, who shares no bytes with the store.
func (l lastLoad) copied() record.Loaded {
	loaded := l.loaded
	loaded.Entries, loaded.Segments = cloneEntries(loaded.Entries), cloneEntries(loaded.Segments)
	loaded.Header = cloneHeader(loaded.Header)
	return loaded
}

// now is the Record as it is, read on from where l ends. It is false when that
// cannot be told, as of a Record that is gone, and then the log is read anew.
func (l lastLoad) now() (lastLoad, bool) {
	var came []record.Entry
	header, end := l.loaded.Header, l.end
	for {
		var batch fileBatch
		// A log has no gap, so the write that follows is under the next position.
		err := end.log.read(end.last+1, &batch)
		if errors.Is(err, record.ErrNotFound) {
			break
		}
		if err != nil {
			return lastLoad{}, false
		}
		came = append(came, batch.Entries...)
		header, end = batch.Header, lastOf(end.log, batch)
	}
	// [DATA-LOSS] the last write must still be there after the look, or the Record was deleted, and what is kept would hide it.
	if !end.stands() {
		return lastLoad{}, false
	}
	if len(came) == 0 {
		return l, true
	}
	return loadOf(l.id, slices.Concat(l.loaded.Segments, l.loaded.Entries, came), header, end), true
}
