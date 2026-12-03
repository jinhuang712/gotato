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
	// trackLimit is the most files of a Workspace whose changes a command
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
		// [LIMITATION] past the limit two walks per command cost too much, so a larger Workspace's changes are not tracked.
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

// trackChanges walks ws again after a command and puts into meta what
// changed since before, unless either walk passed the limit.
func (s *Sandbox) trackChanges(meta map[string]string, ws string, before snapshot) {
	if before == nil {
		return
	}
	if after := takeSnapshot(ws, s.trackLimit); after != nil {
		addChanged(meta, before.changesTo(after))
	}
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
