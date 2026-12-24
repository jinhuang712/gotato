package sandbox

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/models"
)

const (
	// maxKeptBytes is the most the files kept in one Session's Scratchpad take
	// before the oldest are evicted.
	// [LIVENESS] what a long Session keeps stays bounded on disk.
	// [LIMITATION] the log of a background task has the bound of one saved output and is not counted here, since the task may still print to it.
	maxKeptBytes = 256 << 20
	// keptNameBytes is how much of the hash of its content names a kept file.
	keptNameBytes = 8
	// keptFileMode is the mode of a kept file: what a command printed is the
	// person's alone.
	keptFileMode = 0o600
	// keptOutput is the kind of a command's output.
	keptOutput = "output"
)

// keptName is the name of a kept file. A file of any other name is the Agent's
// own, which no eviction touches.
var keptName = regexp.MustCompile(`^(output|page|file)-[0-9a-f]{16}(` + fsname.EndingPattern + `)?$`)

var errNoScratchpad = errors.New("no scratchpad configured")

// nameKept is the name of a file of kind whose content has the hash sum.
func nameKept(kind string, sum []byte, ending string) string {
	return fmt.Sprintf("%s-%x%s", kind, sum[:keptNameBytes], ending)
}

// Keep saves content for session where its commands reach it, and returns how
// the model finds the file. Equal content is saved once. The kind of file is
// "output", "page" or "file", and ending says its type, such as ".md". One that
// tells no type is left out.
func (s *Sandbox) Keep(ctx context.Context, session models.SessionID, kind, ending string, content []byte) (contract.KeptFile, error) {
	sum := sha256.Sum256(content)
	name := nameKept(kind, sum[:], fsname.Ending(ending))
	// [DATA-LOSS] a file of another name would never be evicted, or an eviction would take a file of the Agent for it.
	if !keptName.MatchString(name) {
		return contract.KeptFile{}, fmt.Errorf("sandbox: %q does not name a kept file", name)
	}
	scratch, err := s.commandScratchpad(session)
	if err != nil {
		return contract.KeptFile{}, err
	}
	return s.keeperOf(ctx, session, scratch).keep(name, content)
}

// keeperOf returns the keeper of session, whose Scratchpad is scratch or "".
func (s *Sandbox) keeperOf(ctx context.Context, session models.SessionID, scratch string) keeper {
	k := keeper{dir: scratch, budget: maxKeptBytes, commandsOnly: !s.sharesFiles()}
	if spiller := s.backend.spiller; spiller != nil {
		k.spill = func(name string, data []byte) (string, error) { return spiller.SpillOutput(ctx, session, name, data) }
	}
	return k
}

// keeper saves the files the tools keep for one Session, under names of
// keptName.
type keeper struct {
	// dir is the Scratchpad, or "" when there is none on this machine.
	dir string
	// spill saves a file where the Executor keeps its own, in place of dir. Nil
	// for an Executor that keeps none.
	spill func(name string, data []byte) (ref string, err error)
	// commandsOnly is set when read does not reach what is kept.
	commandsOnly bool
	// budget is the most the kept files of dir take together.
	budget int64
}

// temp returns a new file for content that is not whole yet, which adopt
// takes.
func (k keeper) temp() (*os.File, error) {
	if k.dir == "" && k.spill == nil {
		return nil, errNoScratchpad
	}
	// An empty dir is the system's folder for temporary files.
	return os.CreateTemp(k.dir, ".gotato-output-*.tmp")
}

// keep saves data as name and returns how the model finds it.
func (k keeper) keep(name string, data []byte) (contract.KeptFile, error) {
	ref, err := k.save(name, data)
	return contract.KeptFile{Ref: ref, CommandsOnly: k.commandsOnly}, err
}

// save saves data as name and returns how the model names it.
func (k keeper) save(name string, data []byte) (string, error) {
	switch {
	case k.spill != nil:
		return k.spill(name, data)
	case k.dir == "":
		return "", errNoScratchpad
	}
	target := filepath.Join(k.dir, name)
	if !refreshed(target, int64(len(data))) {
		if err := atomicfile.Write(target, data, keptFileMode); err != nil {
			return "", err
		}
	}
	k.evict(target)
	return target, nil
}

// adopt saves the file at temp as name, as keep does, and leaves nothing at
// temp.
func (k keeper) adopt(name, temp string) (contract.KeptFile, error) {
	defer func() { _ = os.Remove(temp) }()
	ref, err := k.move(name, temp)
	return contract.KeptFile{Ref: ref, CommandsOnly: k.commandsOnly}, err
}

// move is save for the file at temp, which may stay there.
func (k keeper) move(name, temp string) (string, error) {
	if k.spill != nil {
		data, err := os.ReadFile(temp)
		if err != nil {
			return "", err
		}
		return k.spill(name, data)
	}
	info, err := os.Stat(temp)
	if err != nil {
		return "", err
	}
	target := filepath.Join(k.dir, name)
	if !refreshed(target, info.Size()) {
		if err := os.Rename(temp, target); err != nil {
			return "", err
		}
	}
	k.evict(target)
	return target, nil
}

// refreshed reports whether the file at path is already there with size bytes,
// and makes it the newest of its folder when it is.
func refreshed(path string, size int64) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return true
}

// evict removes the oldest kept files of dir until they fit in the budget, and
// never the one at newest.
func (k keeper) evict(newest string) {
	files, total := listKept(k.dir)
	for _, f := range files {
		if total <= k.budget {
			return
		}
		if f.path != newest && os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

// keptFile is a file that a keeper saved.
type keptFile struct {
	path    string
	size    int64
	modTime time.Time
}

// listKept returns the kept files of dir, oldest first, and what they take
// together.
func listKept(dir string) (files []keptFile, total int64) {
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || !keptName.MatchString(entry.Name()) {
			continue
		}
		files = append(files, keptFile{path: filepath.Join(dir, entry.Name()), size: info.Size(), modTime: info.ModTime()})
		total += info.Size()
	}
	slices.SortFunc(files, func(a, b keptFile) int {
		return cmp.Or(a.modTime.Compare(b.modTime), cmp.Compare(a.path, b.path))
	})
	return files, total
}
