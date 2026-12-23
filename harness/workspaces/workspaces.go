// Package workspaces keeps the named Workspaces of a person: a place of work
// that binds several folders and has rules and skills of its own, which every
// conversation in it carries.
//
// A named Workspace is itself a directory, <GlobalDir>/workspaces/<id>, that
// a Session works in as in any folder. It holds workspace.json (its name and
// the folders it binds), AGENTS.md (its rules) and .gotato/skills (its
// skills), so its rules and skills are read as those of any folder. Only the
// folders it binds are new. The package reads and writes those files, and
// nothing else: how a Session carries them is for the registry and the
// sandbox.
package workspaces

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

// Config says where the Workspaces live.
type Config struct {
	// GlobalDir is the person's configuration directory, whose "workspaces"
	// directory holds them. Empty means there are none, and none can be made.
	GlobalDir string
	// Home is the home folder that "~/" stands for. Empty is the home
	// directory of the person who runs the Daemon.
	Home string
}

// Store reads and changes the named Workspaces under one configuration
// directory. It is safe for concurrent use.
type Store struct {
	root, home string
}

// New returns a Store over cfg.
func New(cfg Config) *Store {
	s := &Store{home: cfg.Home}
	if s.home == "" {
		s.home, _ = os.UserHomeDir()
	}
	if cfg.GlobalDir != "" {
		dir, err := filepath.Abs(cfg.GlobalDir)
		if err != nil {
			dir = cfg.GlobalDir
		}
		// A Session in a Workspace works in the real path, and the two are compared.
		s.root = filepath.Join(folder.Real(dir), contract.WorkspacesDir)
	}
	return s
}

// Home is the home folder "~/" stands for.
func (s *Store) Home() string { return s.home }

// Workspace is a named Workspace as its files say.
type Workspace struct {
	// ID is the name of its directory, which a rename leaves as it is.
	ID string
	// Name is the name the person reads.
	Name string
	// Dir is its directory, the one a Session works in.
	Dir     string
	Folders []Folder
	// Problems are what could not be read of its files.
	Problems []string
}

const (
	keyName    = "name"
	keyFolders = "folders"
)

// Find is the Workspace whose directory is dir, or false when dir is not one.
//
// [SECURITY] only a directory directly under the Workspaces directory is a Workspace: a workspace.json anywhere else, as a cloned repository may hold, counts for nothing.
func (s *Store) Find(dir string) (Workspace, bool) {
	if s.root == "" || !filepath.IsAbs(dir) {
		return Workspace{}, false
	}
	dir = filepath.Clean(dir)
	parent, err := os.Stat(filepath.Dir(dir))
	if err != nil {
		return Workspace{}, false
	}
	root, err := os.Stat(s.root)
	if err != nil || !os.SameFile(parent, root) {
		return Workspace{}, false
	}
	w, _, err := s.open(filepath.Base(dir))
	return w, err == nil
}

// Get is the Workspace of an ID, or ErrNotFound.
func (s *Store) Get(id string) (Workspace, error) {
	w, _, err := s.open(id)
	return w, err
}

// Scan lists every Workspace by name. One whose workspace.json cannot be read
// is listed too, with its problem, so it never hides the others; problems are
// what keeps the directory itself from being read.
func (s *Store) Scan() (list []Workspace, problems []string) {
	if s.root == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{err.Error()}
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if w, err := s.Get(entry.Name()); err == nil {
			list = append(list, w)
		}
	}
	slices.SortFunc(list, func(a, b Workspace) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return list, nil
}

// open reads the Workspace of an ID, and the document its workspace.json
// holds, which is nil when the file cannot be read. A directory with no
// workspace.json, or one that is a link, is no Workspace: ErrNotFound.
func (s *Store) open(id string) (Workspace, *settingsfile.Document, error) {
	if s.root == "" || !validID(id) {
		return Workspace{}, nil, fail(ErrNotFound, "%q names no Workspace", id)
	}
	dir := filepath.Join(s.root, id)
	// [SECURITY] a link under the Workspaces directory is no Workspace, since it may lead out of it.
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return Workspace{}, nil, fail(ErrNotFound, "%q names no Workspace", id)
	}
	w := Workspace{ID: id, Name: id, Dir: dir}
	path := filepath.Join(dir, contract.WorkspaceFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Workspace{}, nil, fail(ErrNotFound, "%q names no Workspace", id)
	}
	if err != nil {
		w.Problems = []string{err.Error()}
		return w, nil, nil
	}
	doc, err := settingsfile.Parse(data)
	if err != nil {
		w.Problems = []string{fmt.Sprintf("%s does not parse: %v", path, err)}
		return w, nil, nil
	}
	s.fill(&w, doc)
	return w, doc, nil
}

// fill reads the name and the folders of a document into w.
func (s *Store) fill(w *Workspace, doc *settingsfile.Document) {
	var name string
	if raw := doc.Get(keyName); raw != nil {
		if err := json.Unmarshal(raw, &name); err != nil {
			w.Problems = append(w.Problems, fmt.Sprintf("the name in %s is not text", contract.WorkspaceFile))
		}
	}
	if name = oneLine(name); name != "" {
		w.Name = name
	} else {
		w.Problems = append(w.Problems, fmt.Sprintf("%s names no Workspace; its directory name stands in", contract.WorkspaceFile))
	}
	raw, problems := rawFolders(doc.Get(keyFolders))
	folders, more := s.folderList(raw)
	w.Folders, w.Problems = folders, append(append(w.Problems, problems...), more...)
}

// oneLine is a name on one line, with its spaces single.
func oneLine(name string) string { return strings.Join(strings.Fields(name), " ") }

// rawFolders reads the list of folders of a document, as written. What is not
// text is named in problems and left out.
func rawFolders(value json.RawMessage) (raw, problems []string) {
	if value == nil {
		return nil, nil
	}
	var items []any
	if err := json.Unmarshal(value, &items); err != nil {
		return nil, []string{fmt.Sprintf("the folders in %s are not a list of paths", contract.WorkspaceFile)}
	}
	for _, item := range items {
		if text, ok := item.(string); ok {
			raw = append(raw, text)
		} else {
			problems = append(problems, fmt.Sprintf("a folder in %s is not text: %v", contract.WorkspaceFile, item))
		}
	}
	return raw, problems
}
