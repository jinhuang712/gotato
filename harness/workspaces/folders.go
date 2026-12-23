package workspaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// Folder is one folder a Workspace binds.
type Folder struct {
	// Path is the folder as workspace.json keeps it: cleaned, and absolute or
	// starting with "~/".
	Path string
	// Dir is its absolute path, with "~/" expanded. A link in it stays: a Client
	// is given Path alone, and finds the rules of the folder by it.
	Dir string
	// Missing is true when no directory is there now.
	Missing bool

	info os.FileInfo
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
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		f.Missing, f.info = false, info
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
// folder, such as "~/Downloads" and its absolute path, are one. What cannot be
// read is named in problems and left out.
func (s *Store) folderList(raw []string) (list []Folder, problems []string) {
	for _, one := range raw {
		f, err := s.folderOf(one)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if !slices.ContainsFunc(list, func(other Folder) bool { return sameFolder(other, f) }) {
			list = append(list, f)
		}
	}
	return list, problems
}

// sameFolder reports whether two folders are one: the same path, or the same
// directory by another name, as a link or a letter of another case makes.
func sameFolder(a, b Folder) bool {
	if a.Dir == b.Dir {
		return true
	}
	return a.info != nil && b.info != nil && os.SameFile(a.info, b.info)
}

// paths are the Path of each folder.
func paths(folders []Folder) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f.Path
	}
	return out
}
