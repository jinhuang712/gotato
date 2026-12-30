package sandbox

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

// same reports whether the file at path, stamped now, has the bytes it had. One
// of the same size and another time is read again when its hash is known.
func (was fileStamp) same(path string, now fileStamp) bool {
	if was.size != now.size || was.mod == now.mod {
		return was.size == now.size
	}
	if was.sum == nil {
		return false
	}
	sum := hashFile(path)
	return sum != nil && *sum == *was.sum
}

// changesTo is what a command changed from s to after, in no order.
func (s snapshot) changesTo(after snapshot) []contract.ChangedFile {
	var out []contract.ChangedFile
	for path, now := range after {
		if was, ok := s[path]; !ok {
			out = append(out, contract.ChangedFile{Path: path, Created: true})
		} else if !was.same(path, now) {
			out = append(out, contract.ChangedFile{Path: path})
		}
	}
	for path := range s {
		if _, ok := after[path]; !ok {
			out = append(out, contract.ChangedFile{Path: path, Deleted: true})
		}
	}
	return out
}

// watch is what the folders of a command held before it ran.
type watch struct {
	// folders are real paths.
	folders []string
	// skip names the folders below them that are not of the work.
	skip  func(dir string) bool
	track *tracker
	// before holds the snapshot of each folder, nil for one past the limit.
	before []snapshot
}

// watch takes the snapshots of folders, given by their real paths, before a
// command runs. Each has a limit of its own, so one huge folder does not keep
// the others from being tracked.
func (t *tracker) watch(folders []string, skip func(dir string) bool) watch {
	w := watch{folders: distinctFolders(folders), skip: skip, track: t}
	for _, dir := range w.folders {
		w.before = append(w.before, t.before(dir, skip))
	}
	return w
}

// changed walks the folders again after the command and returns what changed
// since, sorted by path, in each folder that neither walk found past the limit.
func (w watch) changed() []contract.ChangedFile {
	var out []contract.ChangedFile
	for i, dir := range w.folders {
		if w.before[i] == nil {
			continue
		}
		if after := takeSnapshot(dir, w.skip, w.track.limit); after != nil {
			out = append(out, w.before[i].changesTo(after)...)
		}
	}
	slices.SortFunc(out, func(a, b contract.ChangedFile) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// distinctFolders returns folders, each once, and none that lies inside
// another, so no file is walked twice.
func distinctFolders(folders []string) []string {
	var out []string
	for i, dir := range folders {
		walked := slices.ContainsFunc(folders[:i], func(o string) bool { return holds(o, dir) }) ||
			slices.ContainsFunc(folders[i+1:], func(o string) bool { return o != dir && holds(o, dir) })
		if !walked {
			out = append(out, dir)
		}
	}
	return out
}

// holds reports whether path is dir, or lies below it.
func holds(dir, path string) bool {
	_, ok := below(dir, path)
	return ok || dir == path
}
