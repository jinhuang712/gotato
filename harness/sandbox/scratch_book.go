package sandbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// scratchBook serializes local Scratchpad creation, Forget, and Sweep removals
// and tracks per-folder touch generations so Sweep never deletes a recreated
// Session's Scratchpad created after the sweep directory snapshot. The zero
// scratchBook is ready to use.
type scratchBook struct {
	mu sync.Mutex
	// gen grows with each touch, and touched holds the gen of a folder's last
	// one, by the folder's name.
	gen     uint64
	touched map[string]uint64
}

// create touches the Scratchpad dir and creates it when it is missing.
func (b *scratchBook) create(dir string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.touchLocked(filepath.Base(dir))
	return os.MkdirAll(dir, scratchMode)
}

// remove removes the Scratchpad dir and forgets its touches.
func (b *scratchBook) remove(dir string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.touched, filepath.Base(dir))
	return os.RemoveAll(dir)
}

func (b *scratchBook) touchLocked(name string) {
	if b.touched == nil {
		b.touched = map[string]uint64{}
	}
	b.gen++
	b.touched[name] = b.gen
}

// snapshot returns the entries of root, the scratch directory, and the
// generation they were read at.
func (b *scratchBook) snapshot(root string) ([]fs.DirEntry, uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	gen := b.gen
	entries, err := os.ReadDir(root)
	return entries, gen, err
}

// removeIfUntouched removes the Scratchpad dir, named name, unless it was
// touched after the snapshot of generation snapshotGen.
func (b *scratchBook) removeIfUntouched(dir, name string, snapshotGen uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	// [DATA-LOSS] a Session recreated after the sweep snapshot touched this folder; leave it intact.
	if b.touched[name] > snapshotGen {
		return nil
	}
	return os.RemoveAll(dir)
}
