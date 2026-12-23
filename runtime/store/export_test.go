package store

import "context"

// The names below left the public API; the external tests reach them here.

// SetBeforeWrite makes f call fn at the start of every write of a batch, after
// Append has checked its writer.
func SetBeforeWrite(f *FileStore, fn func()) { f.beforeWrite = fn }

// CachedHeads is the number of Records whose last write f remembers.
func CachedHeads(f *FileStore) int {
	f.ends.mu.Lock()
	defer f.ends.mu.Unlock()
	return len(f.ends.byID)
}

// SetDuringBeat makes f call fn in every Beat, where its file work starts.
func SetDuringBeat(f *FileStore, fn func()) { f.duringBeat = fn }

// The Writer's calls for the host, which package host reaches through
// internal/hostlink.
var (
	WithGuard       = withGuard
	WithHolderCheck = withHolderCheck
	WithPublisher   = withPublisher
	WithWaited      = withWaited
)

// Resume is Writer.resume.
func (w *Writer) Resume(ctx context.Context) error { return w.resume(ctx) }
