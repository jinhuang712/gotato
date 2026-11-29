package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	rules    []found
	skills   []found
	folders  []string
	problems []string
}

// stamp is a fingerprint of the scan: each file's path, size and
// modification time, the Folder list and the problems.
func (s *scan) stamp() string {
	var b strings.Builder
	for _, list := range [][]found{s.rules, s.skills} {
		for _, f := range list {
			b.WriteString(f.stat)
			b.WriteByte('\n')
		}
	}
	b.WriteString(strings.Join(s.folders, "\n"))
	b.WriteString("\n\x00")
	b.WriteString(strings.Join(s.problems, "\n"))
	return b.String()
}

func scanAll(globalDir, workspace string) *scan {
	s := &scan{}
	if globalDir != "" {
		s.addFile(LayerGlobal, filepath.Join(globalDir, rulesFile), "")
	}
	if !s.addFile(LayerWorkspace, filepath.Join(workspace, rulesFile), "") {
		s.addFile(LayerWorkspace, filepath.Join(workspace, fallbackFile), "")
	}
	if globalDir != "" {
		s.addSkills(LayerGlobal, filepath.Join(globalDir, "skills"))
	}
	s.addSkills(LayerWorkspace, filepath.Join(workspace, ".gotato", "skills"))
	s.addFolders(workspace)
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

// addFolders lists the AGENTS.md files below the workspace, in lexical order,
// at most maxFolderDepth directories deep and at most maxFolders of them.
func (s *scan) addFolders(workspace string) {
	_ = filepath.WalkDir(workspace, func(path string, entry fs.DirEntry, err error) error {
		// [DATA-LOSS] a directory that cannot be read is named and the walk goes on.
		if err != nil {
			s.problems = append(s.problems, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		rel, _ := filepath.Rel(workspace, path)
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			return enterDir(rel, entry.Name())
		}
		return s.addFolder(workspace, rel, entry.Name())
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
func (s *scan) addFolder(workspace, rel, name string) error {
	if name != rulesFile || depthOf(rel) == 1 {
		return nil
	}
	// [LIVENESS] a huge tree lists a bounded number of folders.
	if len(s.folders) == maxFolders {
		s.problems = append(s.problems, fmt.Sprintf("%s: more than %d folder rule files, only the first %d are listed", workspace, maxFolders, maxFolders))
		return fs.SkipAll
	}
	s.folders = append(s.folders, rel)
	return nil
}
