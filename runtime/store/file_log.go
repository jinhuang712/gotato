package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/record"
)

// recordLog is one Record on disk: the directory of its epoch, with one file for
// each write, named by the write's first position. It answers in the words of a
// store: a log or a write that is gone is record.ErrNotFound, and a position
// that is taken is ErrConflict.
type recordLog struct{ dir string }

// fileBatch is one file of a Record: the Entries of one write, and the Header
// after it.
type fileBatch struct {
	Entries []record.Entry `json:"entries"`
	Header  record.Header  `json:"header"`
}

func (b *fileBatch) size() int { return len(b.Entries) }

// first is the position the write begins at, and last the one it ends at.
func (b *fileBatch) first() uint64 { return b.Entries[0].Seq }
func (b *fileBatch) last() uint64  { return b.Entries[len(b.Entries)-1].Seq }

// past returns the Entries after position after.
func (b *fileBatch) past(after uint64) []record.Entry {
	i := slices.IndexFunc(b.Entries, func(entry record.Entry) bool { return entry.Seq > after })
	if i < 0 {
		return nil
	}
	return b.Entries[i:]
}

// infoBatch is a write read for its Info alone: the Entries are scanned and
// counted but not decoded, so a listing does not build a large write's Entries to
// drop them.
type infoBatch struct {
	Entries []skippedEntry `json:"entries"`
	Header  struct {
		Info record.Info `json:"info"`
	} `json:"header"`
}

func (b *infoBatch) size() int { return len(b.Entries) }

type skippedEntry struct{}

func (*skippedEntry) UnmarshalJSON([]byte) error { return nil }

// segmentBatch is a write read for its segment_closed Entries alone: any other
// Entry is scanned and dropped, so a Record's long past is not held in memory.
type segmentBatch struct {
	Entries []segmentPick `json:"entries"`
}

func (b *segmentBatch) size() int { return len(b.Entries) }

type segmentPick struct{ entry *record.Entry }

func (p *segmentPick) UnmarshalJSON(data []byte) error {
	var head struct {
		Kind core.EventKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &head); err != nil || head.Kind != core.EventKindSegmentClosed {
		return err
	}
	p.entry = new(record.Entry)
	return json.Unmarshal(data, p.entry)
}

// writes returns the first positions of the writes, in order; there is at least
// one. Every reader begins here, so it also clears what the writes that a crash
// cut off left in the directory.
func (l recordLog) writes() ([]uint64, error) {
	names, err := os.ReadDir(l.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, record.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sweepEntries(l.dir, names, tmpPrefix)
	var firsts []uint64
	for _, name := range names {
		if first, ok := firstOf(name.Name()); ok && !name.IsDir() {
			firsts = append(firsts, first)
		}
	}
	if len(firsts) == 0 {
		return nil, record.ErrNotFound
	}
	slices.Sort(firsts)
	return firsts, nil
}

// read reads the write that begins at first into batch, which says how much of
// it the caller wants.
func (l recordLog) read(first uint64, batch interface{ size() int }) error {
	data, err := os.ReadFile(l.path(first))
	if errors.Is(err, os.ErrNotExist) {
		return record.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, batch); err != nil {
		return fmt.Errorf("store: %s: %w", writeName(first), err)
	}
	// No write is without Entries (CheckBatch), so this file is damaged or not ours.
	if batch.size() == 0 {
		return fmt.Errorf("store: %s holds no entries", writeName(first))
	}
	return nil
}

// write writes batch at its first position.
func (l recordLog) write(batch fileBatch) error {
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	// [DATA-LOSS] the file is whole on disk before it has its name, so a power cut leaves no torn write in the log. The syncDir below makes it last.
	tmp, err := writeTemp(l.dir, data, syncOrdered)
	if errors.Is(err, os.ErrNotExist) {
		return record.ErrNotFound
	}
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }()
	// [OWNERSHIP] a link fails when the name exists, so two writers never both write a position.
	err = os.Link(tmp, l.path(batch.first()))
	switch {
	case errors.Is(err, os.ErrExist):
		return ErrConflict
	case errors.Is(err, os.ErrNotExist):
		return record.ErrNotFound
	case err != nil:
		return err
	}
	return syncDir(l.dir)
}

func (l recordLog) path(first uint64) string { return filepath.Join(l.dir, writeName(first)) }

// has reports whether a write begins at first, with no list of the directory. An
// error means that it cannot be told.
func (l recordLog) has(first uint64) (bool, error) {
	_, err := os.Stat(l.path(first))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// load reads the writes back from the last one to the write that holds the last
// Checkpoint, and from the writes before that only their segment_closed Entries.
//
// [LIMITATION] it opens every write before the last Checkpoint's, because no index of the Segments exists yet.
func (l recordLog) load(firsts []uint64) (record.Loaded, error) {
	var tail []fileBatch
	before := firsts
	for i, first := range slices.Backward(firsts) {
		var batch fileBatch
		if err := l.read(first, &batch); err != nil {
			return record.Loaded{}, err
		}
		tail, before = append(tail, batch), firsts[:i]
		if slices.ContainsFunc(batch.Entries, record.Entry.IsCheckpoint) {
			break
		}
	}
	entries, err := l.segments(before)
	if err != nil {
		return record.Loaded{}, err
	}
	for _, batch := range slices.Backward(tail) {
		entries = append(entries, batch.Entries...)
	}
	facts, segments := loadedFrom(entries)
	return record.Loaded{Entries: facts, Segments: segments, Seq: tail[0].last(), Header: tail[0].Header}, nil
}

// segments returns the segment_closed Entries of the writes that begin at firsts.
func (l recordLog) segments(firsts []uint64) ([]record.Entry, error) {
	var out []record.Entry
	for _, first := range firsts {
		var batch segmentBatch
		if err := l.read(first, &batch); err != nil {
			return nil, err
		}
		for _, pick := range batch.Entries {
			if pick.entry != nil {
				out = append(out, *pick.entry)
			}
		}
	}
	return out, nil
}

// after returns the Entries after position after of the writes that begin at
// firsts, at most limit of them when limit is positive. end is the last position
// of the last write when it read that far, and 0 otherwise.
func (l recordLog) after(firsts []uint64, after uint64, limit int) (out []record.Entry, end uint64, err error) {
	// The write that begins at after+1 is the first to read, or the one before
	// where it would be, which may hold it in its middle.
	start, found := slices.BinarySearch(firsts, after+1)
	if !found && start > 0 {
		start--
	}
	for _, first := range firsts[start:] {
		var batch fileBatch
		if err := l.read(first, &batch); err != nil {
			return nil, 0, err
		}
		out = append(out, batch.past(after)...)
		if limit > 0 && len(out) >= limit {
			return out[:limit], 0, nil
		}
		end = batch.last()
	}
	return out, end, nil
}
