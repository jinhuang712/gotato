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
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/models"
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
	named     func(workspace string) (*Named, error)
}

// Load implements Source.
func (l localSource) Load(workspace string) (WorkspaceData, error) {
	var d WorkspaceData
	if l.globalDir != "" {
		own := l.tree(l.globalDir)
		d.addInstructions(rules.LayerGlobal, own, contract.InstructionsFile)
		d.addSkills(rules.LayerGlobal, own, contract.SkillsDir)
		d.addRules(rules.LayerGlobal, l.globalDir)
	}
	if workspace == "" {
		return d, nil
	}
	if err := checkFolder(workspace); err != nil {
		return WorkspaceData{}, err
	}
	d.addFolder(rules.LayerWorkspace, l.tree(workspace))
	d.Folders = d.filesBelow(workspace)
	if l.named != nil {
		named, err := l.named(workspace)
		if err != nil {
			return WorkspaceData{}, err
		}
		if named != nil {
			d.addNamed(l, named)
		}
	}
	return d, nil
}

// checkFolder refuses a workspace that is no directory now, in words the person
// can act on: a conversation can be moved to another folder.
func checkFolder(workspace string) error {
	info, err := os.Stat(workspace)
	if err == nil && info.IsDir() {
		return nil
	}
	gone := "is not there"
	switch {
	case err == nil:
		gone = "is a file now"
	case errors.Is(err, fs.ErrPermission):
		gone = "cannot be opened"
	}
	why := problem.FileError{Path: workspace, Err: errors.New(gone + "; choose another one for this conversation")}
	// [CONTRACT] a workspace is a directory, and a Run is not started in one that is gone.
	return &models.RuntimeError{
		Code: models.CodeInvalidState, Message: "the folder " + workspace + " " + why.Error(), Cause: errors.Join(why, err), NotRun: true,
	}
}

// tree is the folder dir. The person's own is their Global directory and what is
// below it, such as the directory of a named Workspace.
func (l localSource) tree(dir string) tree {
	if l.globalDir == "" {
		return tree{dir: dir}
	}
	rel, err := filepath.Rel(folder.Real(l.globalDir), folder.Real(dir))
	return tree{dir: dir, own: err == nil && filepath.IsLocal(rel)}
}

// addNamed adds what the folders a named Workspace binds hold.
func (d *WorkspaceData) addNamed(l localSource, named *Named) {
	d.Named = named
	d.Problems = append(d.Problems, named.Problems...)
	for _, f := range named.Folders {
		if f.Missing {
			continue
		}
		d.addFolder(rules.LayerFolder, l.tree(f.Dir))
		for _, below := range d.filesBelow(f.Dir) {
			d.Folders = append(d.Folders, filepath.Join(f.Dir, filepath.FromSlash(below)))
		}
	}
}

// addFolder adds what a folder holds for the Agent.
func (d *WorkspaceData) addFolder(layer rules.Layer, t tree) {
	d.addInstructions(layer, t, contract.InstructionsFile, fallbackFile)
	d.addSkills(layer, t, filepath.Join(contract.FolderSettingsDir, contract.SkillsDir))
	d.addRules(layer, t.dir)
}

// addInstructions adds the first of the files names of t that can be read.
func (d *WorkspaceData) addInstructions(layer rules.Layer, t tree, names ...string) {
	for _, name := range names {
		path := filepath.Join(t.dir, name)
		if text, ok := d.read(t, path); ok {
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

// addSkills adds the skills of the folder name of t.
func (d *WorkspaceData) addSkills(layer rules.Layer, t tree, name string) {
	dir := filepath.Join(t.dir, name)
	entries, err := t.entries(dir)
	// [DATA-LOSS] a skills directory that cannot be read is named, so the person sees why its skills are missing.
	if err != nil && !errors.Is(err, errAbsent) {
		d.addProblem(dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, entry.Name(), skillFileName)
		text, ok := d.read(t, path)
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

// read is the text of the file at path in t, and false when none is there.
func (d *WorkspaceData) read(t tree, path string) (string, bool) {
	text, err := t.read(path)
	// [DATA-LOSS] a file that is there and is not read is named, so the person sees why it is missing.
	if err != nil && !errors.Is(err, errAbsent) {
		d.addProblem(path, err)
	}
	return text, err == nil
}

func (d *WorkspaceData) addProblem(path string, err error) {
	d.Problems = append(d.Problems, problem.Of(path, err))
}

// filesBelow lists the files of instructions in the folders below root, by their
// path from it, in lexical order and at most maxFolderDepth folders deep. The
// folders of one workspace share the bound of maxFolders.
func (d *WorkspaceData) filesBelow(root string) []string {
	var list []string
	// The walk does not enter a root that is a link, as a bound folder may be.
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
			return enterDir(path, rel, depth)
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
	if !slices.ContainsFunc(d.Problems, func(p contract.Problem) bool { return p.Why == full }) {
		d.Problems = append(d.Problems, contract.Problem{Path: root, Why: full})
	}
}

// enterDir says whether the walk goes into the directory at path, which is rel
// from the root and depth folders below the one directly under it.
func enterDir(path, rel string, depth int) error {
	if rel == "." {
		return nil
	}
	name := filepath.Base(path)
	if depth >= maxFolderDepth || strings.HasPrefix(name, ".") || skippedDirs[name] {
		return fs.SkipDir
	}
	if depth < maxFolderDepth-1 {
		return nil
	}
	// Nothing below the last level counts, and most folders are there, so one is listed only when it has the file, which costs a look.
	if _, err := os.Lstat(filepath.Join(path, contract.InstructionsFile)); errors.Is(err, fs.ErrNotExist) {
		return fs.SkipDir
	}
	return nil
}
