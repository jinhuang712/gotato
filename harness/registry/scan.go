package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/harness/rules"
)

const (
	rulesFile     = "AGENTS.md"
	fallbackFile  = "CLAUDE.md"
	skillFileName = "SKILL.md"
	// maxFolderDepth is how deep under the workspace Folder rules are looked for.
	maxFolderDepth = 3
	// maxFolders is how many Folder rule files a snapshot lists.
	maxFolders = 50
)

// skippedDirs are directories that never hold Folder rules worth reading.
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "testdata": true}

// found is one file a snapshot is built from.
type found struct {
	layer Layer
	path  string
	size  int64
	// name is the skill's directory name; empty for a rule file.
	name string
	stat string
}

// scan is what the files of a workspace look like now, read without opening
// a file, so Pin can tell whether its snapshot still holds.
type scan struct {
	rules       []found
	atomicRules []rules.Rule
	skills      []found
	folders     []string
	problems    []string
	// named is the Workspace the scan is of, nil for a plain folder.
	named *Named
	// full says the list of Folder rule files reached its bound.
	full bool
}

// stamp is a fingerprint of the scan: each file's path, size and
// modification time, atomic rule content revisions, the Folder list and the
// problems.
func (s *scan) stamp() string {
	var b strings.Builder
	for _, list := range [][]found{s.rules, s.skills} {
		for _, f := range list {
			b.WriteString(f.stat)
			b.WriteByte('\n')
		}
	}
	b.WriteString("\x00")
	b.WriteString(atomicRulesStamp(s.atomicRules))
	b.WriteString(strings.Join(s.folders, "\n"))
	b.WriteString("\n\x00")
	b.WriteString(strings.Join(s.problems, "\n"))
	b.WriteString("\x00" + s.named.fingerprint())
	return b.String()
}

func scanAll(globalDir, workspace string, named *Named) *scan {
	s := &scan{named: named}
	if globalDir != "" {
		s.addFile(LayerGlobal, filepath.Join(globalDir, rulesFile), "")
	}
	if workspace != "" {
		if !s.addFile(LayerWorkspace, filepath.Join(workspace, rulesFile), "") {
			s.addFile(LayerWorkspace, filepath.Join(workspace, fallbackFile), "")
		}
	}
	if globalDir != "" {
		s.addSkills(LayerGlobal, filepath.Join(globalDir, "skills"))
	}
	if workspace != "" {
		s.addSkills(LayerWorkspace, filepath.Join(workspace, ".gotato", "skills"))
		s.addFolders(workspace, "")
	}
	if named != nil {
		s.addBound(named)
	}
	atomic, probs := scanAtomicRules(globalDir, workspace, named)
	s.atomicRules = atomic
	s.problems = append(s.problems, probs...)
	return s
}

// addFile records a regular file when it exists and says whether it did.
func (s *scan) addFile(layer Layer, path, name string) bool {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	// [DATA-LOSS] a file that cannot be read is named, so the person sees why a rule is missing.
	if err != nil {
		s.problems = append(s.problems, fmt.Sprintf("%s: %v", path, err))
		return false
	}
	if !info.Mode().IsRegular() {
		return false
	}
	f := found{layer: layer, path: path, size: info.Size(), name: name,
		stat: fmt.Sprintf("%s\x00%d\x00%d", path, info.Size(), info.ModTime().UnixNano())}
	if name == "" {
		s.rules = append(s.rules, f)
	} else {
		s.skills = append(s.skills, f)
	}
	return true
}

func (s *scan) addSkills(layer Layer, dir string) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	// [DATA-LOSS] a skills directory that cannot be read is named, so the person sees why its skills are missing.
	if err != nil {
		s.problems = append(s.problems, fmt.Sprintf("%s: %v", dir, err))
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		s.addFile(layer, filepath.Join(dir, entry.Name(), skillFileName), entry.Name())
	}
}

// addFolders lists the AGENTS.md files below root, in lexical order, at most
// maxFolderDepth directories deep. All the roots of a scan share one bound of
// maxFolders. A file is listed by its path relative to root, or when base is
// not empty by its absolute path below base.
func (s *scan) addFolders(root, base string) {
	if s.full {
		return
	}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		// [DATA-LOSS] a directory that cannot be read is named and the walk goes on.
		if err != nil {
			s.problems = append(s.problems, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			return enterDir(rel, entry.Name())
		}
		return s.addFolder(root, base, rel, entry.Name())
	})
}

// depthOf is how many directories below the workspace a path is, counting
// the path itself.
func depthOf(rel string) int { return strings.Count(rel, "/") + 1 }

// enterDir says whether the walk goes into a directory.
func enterDir(rel, name string) error {
	if rel == "." {
		return nil
	}
	if depthOf(rel) > maxFolderDepth || strings.HasPrefix(name, ".") || skippedDirs[name] {
		return fs.SkipDir
	}
	return nil
}

// addFolder lists one file when it is a Folder rule file.
func (s *scan) addFolder(root, base, rel, name string) error {
	if name != rulesFile || depthOf(rel) == 1 {
		return nil
	}
	// [LIVENESS] a huge tree lists a bounded number of folders.
	if len(s.folders) == maxFolders {
		s.problems = append(s.problems, fmt.Sprintf("%s: more than %d folder rule files, only the first %d are listed", root, maxFolders, maxFolders))
		s.full = true
		return fs.SkipAll
	}
	if base != "" {
		rel = filepath.Join(base, filepath.FromSlash(rel))
	}
	s.folders = append(s.folders, rel)
	return nil
}
