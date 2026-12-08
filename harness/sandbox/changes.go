package sandbox

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// trackLimit is the most files of one folder whose changes a command
	// tracks. A walk of 43,000 files took about 0.1 s on a Mac with a warm
	// cache, and a command walks twice.
	trackLimit = 100_000
	// changedListMax is the most changed files a result lists; the rest are
	// counted, so a command that installs a package does not fill the Record.
	changedListMax = 100
)

// fileStamp is what a walk keeps of a regular file.
type fileStamp struct {
	size int64
	mod  int64
}

// snapshot is the stamp of each regular file under a folder, by its absolute
// path.
type snapshot map[string]fileStamp

// takeSnapshot walks root and stamps each regular file, skipping the
// folders of Git. It is nil when root holds more than limit files.
func takeSnapshot(root string, limit int) snapshot {
	files := snapshot{}
	full := false
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case d.IsDir() && d.Name() == ".git":
			// A command of Git rewrites its own folder, which is no change of the person's files.
			return filepath.SkipDir
		case !d.Type().IsRegular():
			return nil
		}
		// [LIMITATION] past the limit two walks per command cost too much, so a larger folder's changes are not tracked.
		if len(files) == limit {
			full = true
			return filepath.SkipAll
		}
		if info, err := d.Info(); err == nil {
			files[path] = fileStamp{size: info.Size(), mod: info.ModTime().UnixNano()}
		}
		return nil
	})
	if full {
		return nil
	}
	return files
}

// changesTo is what a command changed from s to after, sorted by path.
func (s snapshot) changesTo(after snapshot) []contract.ChangedFile {
	var out []contract.ChangedFile
	for path, now := range after {
		was, ok := s[path]
		switch {
		case !ok:
			out = append(out, contract.ChangedFile{Path: path, Created: true})
		case was != now:
			out = append(out, contract.ChangedFile{Path: path})
		}
	}
	for path := range s {
		if _, ok := after[path]; !ok {
			out = append(out, contract.ChangedFile{Path: path, Deleted: true})
		}
	}
	slices.SortFunc(out, func(a, b contract.ChangedFile) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// tracked is the snapshots of the folders a command's changes are named in,
// by folder. A folder past the limit has none.
type tracked map[string]snapshot

// tracking is what a command's changes are found from: the folders it is
// tracked in and what they held before.
type tracking struct {
	s      *Sandbox
	roots  []string
	before tracked
}

// startTracking walks the folders of a command, before it runs.
func (s *Sandbox) startTracking(ws string) tracking {
	roots := s.trackRoots(ws)
	return tracking{s: s, roots: roots, before: s.walk(roots)}
}

// report walks the folders again after the command and puts into meta what
// changed since, in each folder that neither walk found past the limit.
func (t tracking) report(meta map[string]string) {
	after := t.s.walk(t.roots)
	var changed []contract.ChangedFile
	for root, was := range t.before {
		if now, ok := after[root]; ok {
			changed = append(changed, was.changesTo(now)...)
		}
	}
	slices.SortFunc(changed, func(a, b contract.ChangedFile) int { return strings.Compare(a.Path, b.Path) })
	addChanged(meta, changed)
}

// walk takes the snapshot of each folder; each has the limit of its own, so
// one huge folder does not keep the others from being tracked.
func (s *Sandbox) walk(roots []string) tracked {
	out := tracked{}
	for _, root := range roots {
		if snap := takeSnapshot(root, s.trackLimit); snap != nil {
			out[root] = snap
		}
	}
	return out
}

// trackRoots are the folders to walk for a command in ws: the workspace and
// the folders bound to it, each once, and none that lies inside another.
func (s *Sandbox) trackRoots(ws string) []string {
	all := []string{filepath.Clean(ws)}
	if s.cfg.Folders != nil {
		for _, dir := range s.cfg.Folders(ws) {
			if abs, err := filepath.Abs(dir); err == nil {
				all = append(all, abs)
			}
		}
	}
	var roots []string
	for i, dir := range all {
		inside := slices.ContainsFunc(all[:i], func(other string) bool { return within(other, dir) }) ||
			slices.ContainsFunc(all[i+1:], func(other string) bool { return other != dir && within(other, dir) })
		if !inside {
			roots = append(roots, dir)
		}
	}
	return roots
}

// within reports whether path is dir, or lies below it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// addChanged puts files into meta: the first changedListMax of them, and the
// count of the rest.
func addChanged(meta map[string]string, files []contract.ChangedFile) {
	if len(files) == 0 {
		return
	}
	listed := files[:min(len(files), changedListMax)]
	data, _ := json.Marshal(listed)
	meta[contract.MetaChanged] = string(data)
	if more := len(files) - len(listed); more > 0 {
		meta[contract.MetaChangedMore] = strconv.Itoa(more)
	}
}
