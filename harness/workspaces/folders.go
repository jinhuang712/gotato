package workspaces

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/internal/folder"
)

// Folder is one folder a Workspace binds.
type Folder struct {
	// Path is the folder as workspace.json keeps it: cleaned, and absolute or
	// starting with "~/".
	Path string
	// Dir is its real path, by which its rules and the Sessions in it go, as
	// far as it is there.
	Dir string
	// Missing is true when no directory is there now.
	Missing bool
}

// homePrefix starts a folder in the person's home folder.
const homePrefix = "~/"

// unprintable reports a rune that would end a line, or does not show.
func unprintable(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

// folderOf reads one folder as the person or the Agent wrote it.
func (s *Store) folderOf(raw string) (Folder, error) {
	path := strings.TrimSpace(raw)
	switch {
	case path == "":
		return Folder{}, errors.New("a folder is empty")
	// [SECURITY] a path with a line break would start a line of its own in the instruction the model reads.
	case strings.ContainsFunc(path, unprintable):
		return Folder{}, fmt.Errorf("the folder %q holds a control character", path)
	}
	rest, home := strings.CutPrefix(filepath.ToSlash(path), homePrefix)
	var dir string
	switch {
	case home && s.home == "":
		return Folder{}, fmt.Errorf("the folder %q starts with ~/ but there is no home folder", path)
	case home:
		dir = filepath.Join(s.home, filepath.FromSlash(rest))
	case filepath.IsAbs(path):
		dir = filepath.Clean(path)
	default:
		return Folder{}, fmt.Errorf("the folder %q is not an absolute path, and does not start with ~/", path)
	}
	f := Folder{Path: dir, Dir: dir, Missing: true}
	if home {
		f.Path = s.spell(dir)
	}
	if resolved, err := folder.Resolve(dir); err == nil {
		f.Dir, f.Missing = resolved, false
	} else {
		f.Dir = folder.Real(dir)
	}
	return f, nil
}

// spell writes dir as "~/..." when it lies below the home folder.
func (s *Store) spell(dir string) string {
	rel, err := filepath.Rel(s.home, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return dir
	}
	return homePrefix + filepath.ToSlash(rel)
}

// folderList reads the folders of a list, each once: two spellings of one
// folder, such as "~/Downloads", its absolute path and a link to it, are one.
// What cannot be read is named in problems and left out.
func (s *Store) folderList(raw []string) (list []Folder, problems []string) {
	for _, one := range raw {
		f, err := s.folderOf(one)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if !slices.ContainsFunc(list, func(other Folder) bool { return other.Dir == f.Dir }) {
			list = append(list, f)
		}
	}
	return list, problems
}

// paths are the Path of each folder.
func paths(folders []Folder) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f.Path
	}
	return out
}
