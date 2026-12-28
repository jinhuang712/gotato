package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/runtime/record"
)

// FileStore keeps each Record in a directory of its own epoch, one file per
// write, named by the write's first position:
//
//	<dir>/<id>/<epoch>/00000000000000000001.json   {"entries":[…],"header":{…}}
//	<dir>/<id>/<epoch>/00000000000000000003.json
//	<dir>/.instances/<instance>.json               one Liveness row per Instance
//
// <id> is the file name of the ID (nameOf): an ID of lowercase ASCII is its own
// name, and any other character is spelled out, so two IDs never share a
// directory on a file system that ignores case. <epoch> is a hash of the
// Record's epoch. A write goes to a temporary file first, is synced, and is
// then linked to its name. Linking fails when the name exists, so two writers
// can never both write a position, also from two processes on one directory,
// and a crash never leaves a torn write behind.
// The epoch is in the path, so a writer of a Record that was deleted and
// created again under the same ID finds no directory to write into, however
// late it checks. Create builds the Record's directory under a temporary name
// and renames it to <id>, which fails when the ID is taken. Liveness rows are
// timed by this machine's clock. It is Records, Liveness and Lister, and a
// Store takes it for each: Store{Records: f, Liveness: f}.
type FileStore struct {
	dir string
	now func() time.Time

	ends lastWrites

	// beatMu orders the heartbeats of this handle.
	//
	// [LIVENESS] it is a lock of its own, so that a heartbeat on a slow disk holds no Append.
	beatMu sync.Mutex

	// beforeWrite, when set, runs before every write, after Append has checked
	// the writer: a test hook that holds a write in that window.
	beforeWrite func()
	// duringBeat, when set, runs in Beat where it starts its file work: a test
	// hook that holds a heartbeat there, as a slow disk would.
	duringBeat func()
}

// NewFileStore returns a store that keeps its Records under dir. It creates dir,
// with any missing parents, when it does not exist, so a service needs no setup
// step; an empty dir, or one that cannot be created, is an error.
func NewFileStore(dir string, options ...Option) (*FileStore, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("store: store directory is empty")
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	sweepDir(dir, creatingPrefix, deletedPrefix)
	sweepDir(filepath.Join(dir, instancesDir), tmpPrefix)
	return &FileStore{dir: dir, now: newStoreConfig(options).now}, nil
}

func (f *FileStore) recordDir(id string) string { return filepath.Join(f.dir, nameOf(id)) }

// logOf is the log of the Record created under id with this epoch, whether or
// not it is there.
func (f *FileStore) logOf(id, epoch string) recordLog {
	return recordLog{filepath.Join(f.recordDir(id), epochName(epoch))}
}

// currentLog finds the log of the Record under id: ErrNotFound when there is
// none.
func (f *FileStore) currentLog(id string) (recordLog, error) {
	dir := f.recordDir(id)
	names, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return recordLog{}, record.ErrNotFound
	}
	if err != nil {
		return recordLog{}, err
	}
	var current recordLog
	for _, name := range names {
		switch path := filepath.Join(dir, name.Name()); {
		case strings.HasPrefix(name.Name(), "."):
		case !name.IsDir():
			return recordLog{}, fmt.Errorf("store: unexpected file %s in the file store", path)
		case current.dir != "":
			return recordLog{}, fmt.Errorf("store: %s holds more than one Record", dir)
		default:
			current.dir = path
		}
	}
	if current.dir == "" {
		return recordLog{}, record.ErrNotFound
	}
	return current, nil
}

// open finds the log of the Record under id and the first positions of its
// writes, in order.
func (f *FileStore) open(id string) (recordLog, []uint64, error) {
	if err := checkFileID(id); err != nil {
		return recordLog{}, nil, err
	}
	log, err := f.currentLog(id)
	if err != nil {
		return recordLog{}, nil, err
	}
	firsts, err := log.writes()
	return log, firsts, err
}

// write writes batch into log.
func (f *FileStore) write(log recordLog, batch fileBatch) error {
	if f.beforeWrite != nil {
		f.beforeWrite()
	}
	return log.write(batch)
}

// Create implements Records.
func (f *FileStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkFileID(id); err != nil {
		return err
	}
	if err := CheckBatch(0, entries, h); err != nil {
		return err
	}
	if _, err := f.currentLog(id); !errors.Is(err, record.ErrNotFound) {
		if err == nil {
			return ErrExists
		}
		return err
	}
	batch := fileBatch{Entries: entries, Header: h}
	if err := f.build(id, batch); err != nil {
		return err
	}
	f.ends.keep(id, lastOf(f.logOf(id, h.Epoch), batch))
	return nil
}

// build makes a new Record of its first write: under a temporary name, which it
// then renames to the Record's in one step.
func (f *FileStore) build(id string, batch fileBatch) error {
	building, err := os.MkdirTemp(f.dir, creatingPrefix)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(building) }()
	log := recordLog{filepath.Join(building, epochName(batch.Header.Epoch))}
	if err := os.Mkdir(log.dir, dirMode); err != nil {
		return err
	}
	if err := f.write(log, batch); err != nil {
		return err
	}
	// [DATA-LOSS] the epoch's directory is durable before the rename shows the Record, or a power cut leaves an ID with nothing under it.
	if err := syncDir(building); err != nil {
		return err
	}
	// [OWNERSHIP] a rename onto a directory that holds a Record fails, so of two creators of one ID one wins, and the other's epoch never gets a directory beside the winner's.
	err = os.Rename(building, f.recordDir(id))
	if errors.Is(err, os.ErrExist) {
		return ErrExists
	}
	if err != nil {
		return err
	}
	return syncDir(f.dir)
}

// Append implements Records.
func (f *FileStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkFileID(id); err != nil {
		return err
	}
	if err := CheckBatch(after, entries, h); err != nil {
		return err
	}
	// [OWNERSHIP] the write goes into the directory of the writer's own epoch, which a Record deleted, or created again, does not have: so the directory is the check, however late the write comes.
	log := f.logOf(id, h.Epoch)
	end, err := f.endOf(id, log, after)
	if err != nil {
		return err
	}
	if end != after {
		return ErrConflict
	}
	batch := fileBatch{Entries: entries, Header: h}
	if err := f.write(log, batch); err != nil {
		return err
	}
	f.ends.keep(id, lastOf(log, batch))
	return nil
}

// endOf returns the last position in log. It takes the one this process
// remembers when that is want, which the caller hopes for, and its write is
// still there, and reads the log otherwise.
func (f *FileStore) endOf(id string, log recordLog, want uint64) (uint64, error) {
	if seen := f.ends.of(id); seen.log == log && seen.last == want && seen.stands() {
		return want, nil
	}
	firsts, err := log.writes()
	if err != nil {
		return 0, err
	}
	var last fileBatch
	if err := log.read(firsts[len(firsts)-1], &last); err != nil {
		return 0, err
	}
	f.ends.keep(id, lastOf(log, last))
	return last.last(), nil
}

// Load implements Records.
func (f *FileStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if err := ctx.Err(); err != nil {
		return record.Loaded{}, err
	}
	log, firsts, err := f.open(id)
	if err != nil {
		return record.Loaded{}, err
	}
	return log.load(firsts)
}

// Log implements Records. A look past the last write this process saw costs
// the same however many writes the Record has, since an idle Session stream
// looks every second.
func (f *FileStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.ends.of(id).endsAt(after) {
		return nil, nil
	}
	log, firsts, err := f.open(id)
	if err != nil {
		return nil, err
	}
	entries, end, err := log.after(firsts, after, limit)
	if err == nil && end > 0 {
		f.ends.keep(id, lastWrite{log: log, first: firsts[len(firsts)-1], last: end})
	}
	return entries, err
}

// List implements Lister: a page of the Records, the most recently updated
// first, of defaultListLimit when the query names no Limit. It has no index to
// page by, so it looks at every Record, and reads the last write of those that
// were written since this process saw them last. A Record that is gone when its
// turn comes is left out; the ones that cannot be read fail the listing
// together.
func (f *FileStore) List(ctx context.Context, q ListQuery) (ListPage, error) {
	if err := ctx.Err(); err != nil {
		return ListPage{}, err
	}
	names, err := os.ReadDir(f.dir)
	if err != nil {
		return ListPage{}, err
	}
	infos := make([]record.Info, 0, len(names))
	listed := make(map[string]bool, len(names))
	var unreadable []error
	for _, name := range names {
		id, ok := idOf(name.Name())
		if !ok || !name.IsDir() || strings.HasPrefix(name.Name(), ".") {
			continue
		}
		info, err := f.info(id)
		switch {
		case errors.Is(err, record.ErrNotFound):
		case err != nil:
			unreadable = append(unreadable, fmt.Errorf("%s: %w", id, err))
		default:
			infos = append(infos, info)
			listed[id] = true
		}
	}
	f.ends.dropOthers(listed) // another process may have deleted them
	if len(unreadable) > 0 {
		return ListPage{}, fmt.Errorf("store: %d unreadable session(s): %w", len(unreadable), errors.Join(unreadable...))
	}
	return pageOf(infos, q)
}

// info returns a Record's Info: what this process saw of it while that is
// current, or else what the Header of its last write says.
func (f *FileStore) info(id string) (record.Info, error) {
	if info, ok := f.ends.of(id).current(); ok {
		return info, nil
	}
	log, firsts, err := f.open(id)
	if err != nil {
		return record.Info{}, err
	}
	first := firsts[len(firsts)-1]
	var last infoBatch
	if err := log.read(first, &last); err != nil {
		return record.Info{}, err
	}
	info := last.Header.Info
	f.ends.keep(id, lastWrite{log: log, first: first, last: first + uint64(last.size()) - 1, info: &info})
	return cloneInfo(info), nil
}

// Delete implements Records. The Record's directory is renamed away first, so
// a writer that appends meanwhile gets ErrNotFound instead of bringing it
// back.
func (f *FileStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkFileID(id); err != nil {
		return err
	}
	tomb := filepath.Join(f.dir, deletedPrefix+nameOf(id)+"-"+text.NewID()[:8])
	err := os.Rename(f.recordDir(id), tomb)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// The Record is gone now, whether or not its files can be removed, so a
	// retry says not found.
	f.ends.drop(id)
	if err != nil {
		return record.ErrNotFound
	}
	return f.removeTomb(id, tomb)
}

// removeTomb removes the files of a deleted Record. What it leaves behind on a
// failure, a later sweep takes.
func (f *FileStore) removeTomb(id, tomb string) error {
	// [OWNERSHIP] the rename keeps the old modification time, by which a sweep of another process would take the tomb for a leftover.
	now := time.Now()
	_ = os.Chtimes(tomb, now, now)
	// [DATA-LOSS] the rename is durable before any file goes, so after a power cut the Record is whole or gone and never whole but for some writes.
	if err := syncDir(f.dir); err != nil {
		return err
	}
	if err := os.RemoveAll(tomb); err != nil {
		return fmt.Errorf("store: %s is deleted, but its files were not all removed: %w", id, err)
	}
	return nil
}

var (
	_ Records  = (*FileStore)(nil)
	_ Lister   = (*FileStore)(nil)
	_ Liveness = (*FileStore)(nil)
)
