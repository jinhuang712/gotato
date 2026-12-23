package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/harness/rules"
)

const (
	// fallbackFile is read in a folder that holds no contract.InstructionsFile.
	fallbackFile  = "CLAUDE.md"
	skillFileName = "SKILL.md"
	// maxFolderDepth is how deep under the workspace files of instructions are
	// looked for.
	maxFolderDepth = 3
	// maxFolders is how many files of instructions below a workspace are listed.
	maxFolders = 50
)

// skippedDirs are directories whose files of instructions are not the
// project's own.
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "testdata": true}

// localSource describes a workspace by the files of this machine.
type localSource struct {
	globalDir string
	named     func(workspace string) (Named, bool)
}

// Load implements Source.
func (l localSource) Load(workspace string) (WorkspaceData, error) {
	var d WorkspaceData
	if l.globalDir != "" {
		d.addInstructions(rules.LayerGlobal, filepath.Join(l.globalDir, contract.InstructionsFile))
		d.addSkills(rules.LayerGlobal, filepath.Join(l.globalDir, contract.SkillsDir))
		d.addRules(rules.LayerGlobal, l.globalDir)
	}
	if workspace == "" {
		return d, nil
	}
	info, err := os.Stat(workspace)
	if err != nil {
		return WorkspaceData{}, err
	}
	// [CONTRACT] a workspace is a directory.
	if !info.IsDir() {
		return WorkspaceData{}, fmt.Errorf("%s is not a directory", workspace)
	}
	d.addFolder(rules.LayerWorkspace, workspace)
	d.Folders = d.filesBelow(workspace)
	if l.named != nil {
		if named, ok := l.named(workspace); ok {
			d.addNamed(&named)
		}
	}
	return d, nil
}

// addNamed adds what the folders a named Workspace binds hold.
func (d *WorkspaceData) addNamed(named *Named) {
	d.Named = named
	d.Problems = append(d.Problems, named.Problems...)
	for _, f := range named.Folders {
		if f.Missing {
			continue
		}
		d.addFolder(rules.LayerFolder, f.Dir)
		for _, below := range d.filesBelow(f.Dir) {
			d.Folders = append(d.Folders, filepath.Join(f.Dir, filepath.FromSlash(below)))
		}
	}
}

// addFolder adds what a folder holds for the Agent.
func (d *WorkspaceData) addFolder(layer rules.Layer, dir string) {
	d.addInstructions(layer, filepath.Join(dir, contract.InstructionsFile), filepath.Join(dir, fallbackFile))
	d.addSkills(layer, filepath.Join(dir, contract.FolderSettingsDir, contract.SkillsDir))
	d.addRules(layer, dir)
}

// addInstructions adds the first of paths that is there.
func (d *WorkspaceData) addInstructions(layer rules.Layer, paths ...string) {
	for _, path := range paths {
		if text, ok := d.read(path); ok {
			d.Instructions = append(d.Instructions, InstructionsDoc{Layer: layer, Path: path, Text: text})
			return
		}
	}
}

func (d *WorkspaceData) addRules(layer rules.Layer, dir string) {
	kept, err := rules.DirOf(layer, dir)
	if err != nil {
		d.addProblem(dir, err)
		return
	}
	files, problems := kept.Files()
	d.Rules = append(d.Rules, files...)
	d.Problems = append(d.Problems, problems...)
}

func (d *WorkspaceData) addSkills(layer rules.Layer, dir string) {
	entries, err := os.ReadDir(dir)
	// [DATA-LOSS] a skills directory that cannot be read is named, so the person sees why its skills are missing.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		d.addProblem(dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, entry.Name(), skillFileName)
		text, ok := d.read(path)
		if !ok {
			continue
		}
		skill, err := parseSkill(entry.Name(), text)
		// [DATA-LOSS] a skill whose file cannot be read as one is named, so the person sees why it is missing.
		if err != nil {
			d.addProblem(path, err)
			continue
		}
		skill.Layer, skill.Path = layer, path
		d.Skills = append(d.Skills, skill)
	}
}

// read is the text of a regular file, and false when none is there.
func (d *WorkspaceData) read(path string) (string, bool) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return "", false
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(path)
	}
	// [DATA-LOSS] a file that cannot be read is named, so the person sees why it is missing.
	if err != nil {
		d.addProblem(path, err)
		return "", false
	}
	return string(data), true
}

func (d *WorkspaceData) addProblem(path string, err error) {
	d.Problems = append(d.Problems, problemOf(path, err))
}

// problemOf says what is wrong with the file at path, which it names once.
func problemOf(path string, err error) string {
	var at *fs.PathError
	if errors.As(err, &at) && at.Path == path {
		err = at.Err
	}
	return fmt.Sprintf("%s: %v", path, err)
}

// filesBelow lists the files of instructions in the folders below root, by their
// path from it, in lexical order and at most maxFolderDepth folders deep. The
// folders of one workspace share the bound of maxFolders.
func (d *WorkspaceData) filesBelow(root string) []string {
	var list []string
	// The walk does not enter a root that is a link, as a bound folder may be, or the folder of a Session stored before.
	walked := folder.Real(root)
	_ = filepath.WalkDir(walked, func(path string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(walked, path)
		// [DATA-LOSS] a directory that cannot be read is named and the walk goes on.
		if err != nil {
			d.addProblem(filepath.Join(root, rel), err)
			return nil
		}
		depth := strings.Count(filepath.ToSlash(rel), "/")
		if entry.IsDir() {
			return enterDir(rel, entry.Name(), depth)
		}
		if entry.Name() != contract.InstructionsFile || depth == 0 {
			return nil
		}
		// [LIVENESS] a huge tree lists a bounded number of folders.
		if len(d.Folders)+len(list) == maxFolders {
			d.noteFull(root)
			return fs.SkipAll
		}
		list = append(list, filepath.ToSlash(rel))
		return nil
	})
	return list
}

// noteFull says once that not every file of instructions below is listed.
func (d *WorkspaceData) noteFull(root string) {
	full := fmt.Sprintf("more than %d folder rule files, only the first %d are listed", maxFolders, maxFolders)
	if !slices.ContainsFunc(d.Problems, func(p string) bool { return strings.HasSuffix(p, full) }) {
		d.Problems = append(d.Problems, root+": "+full)
	}
}

// enterDir says whether the walk goes into a directory, which is depth folders
// below the one directly under the root.
func enterDir(rel, name string, depth int) error {
	if rel != "." && (depth >= maxFolderDepth || strings.HasPrefix(name, ".") || skippedDirs[name]) {
		return fs.SkipDir
	}
	return nil
}
