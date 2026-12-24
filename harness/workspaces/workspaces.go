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
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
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

	mu sync.Mutex
	// last are the last good readings of each workspace.json, by ID.
	last map[string]*settingsfile.Kept[*settingsfile.Document]
}

// New returns a Store over cfg.
func New(cfg Config) *Store {
	s := &Store{home: cfg.Home, last: map[string]*settingsfile.Kept[*settingsfile.Document]{}}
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
	Problems []contract.Problem
	// Unknown is why nothing is known of its name and its folders, the refusal
	// of what works with them: its workspace.json cannot be read, and never
	// was. It is nil once it was, and what the file said last then stays.
	Unknown error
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
	w, err := s.Get(filepath.Base(dir))
	return w, err == nil
}

// Scan lists every Workspace by name. One whose workspace.json cannot be read
// is listed too, with its problem, so it never hides the others; problems are
// what keeps the directory itself from being read.
func (s *Store) Scan() (list []Workspace, problems []contract.Problem) {
	if s.root == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []contract.Problem{problem.Of(s.root, err)}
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

// Get is the Workspace of an ID. A workspace.json that cannot be read, such as
// one in the middle of an edit, is a problem beside what it said last. A
// directory with no workspace.json, or one that is a link, is no Workspace:
// ErrNotFound.
func (s *Store) Get(id string) (Workspace, error) {
	if !s.has(id) {
		s.forget(id)
		return Workspace{}, refusal.Of(ErrNotFound, "%q names no Workspace", id)
	}
	w := Workspace{ID: id, Name: id, Dir: filepath.Join(s.root, id)}
	now := s.lastOf(id).Read(func() (*settingsfile.Document, error) { return s.readSettings(id) })
	if now.Problem != nil {
		w.Problems = []contract.Problem{problem.Of(s.settings(id).Path(), now.Problem)}
	}
	if w.Unknown = now.Unknown; w.Unknown == nil {
		s.fill(&w, now.Value)
	}
	return w, nil
}

// readSettings reads the workspace.json of an ID. One whose folders are no list
// is not read either, since it does not say that the Workspace binds none.
func (s *Store) readSettings(id string) (*settingsfile.Document, error) {
	doc, err := s.settings(id).Read()
	if err != nil {
		return nil, err
	}
	var folders []json.RawMessage
	if _, err := doc.Decode(&folders, keyFolders); err != nil {
		path := s.settings(id).Path()
		return nil, fmt.Errorf("%s: %w", path, problem.FileError{Path: path, Err: err})
	}
	return doc, nil
}

// lastOf is the last good reading of the workspace.json of an ID.
func (s *Store) lastOf(id string) *settingsfile.Kept[*settingsfile.Document] {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.last[id]
	if kept == nil {
		kept = &settingsfile.Kept[*settingsfile.Document]{}
		s.last[id] = kept
	}
	return kept
}

// forget drops the last reading of a Workspace that is gone, so that another of
// its ID is not taken for it.
func (s *Store) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.last, id)
}

// has reports whether id names a Workspace.
func (s *Store) has(id string) bool {
	if s.root == "" || !validID(id) {
		return false
	}
	// [SECURITY] a link under the Workspaces directory is no Workspace, since it may lead out of it.
	if info, err := os.Lstat(filepath.Join(s.root, id)); err != nil || !info.IsDir() {
		return false
	}
	_, err := os.Stat(s.settings(id).Path())
	return !errors.Is(err, fs.ErrNotExist)
}

// settings is the workspace.json of an ID. Those of all Workspaces are changed
// one at a time, and the lock lies beside their directories, which are the
// person's to work in.
func (s *Store) settings(id string) settingsfile.File {
	return settingsfile.In(s.root, filepath.Join(id, contract.WorkspaceFile))
}

// fill reads the name and the folders of a document into w.
func (s *Store) fill(w *Workspace, doc *settingsfile.Document) {
	path := s.settings(w.ID).Path()
	wrong := func(err error) { w.Problems = append(w.Problems, problem.Of(path, err)) }
	var name string
	if raw := doc.Get(keyName); raw != nil {
		if err := json.Unmarshal(raw, &name); err != nil {
			wrong(errors.New("the name is not text"))
		}
	}
	if name = oneLine(name); name != "" {
		w.Name = name
	} else {
		wrong(errors.New("names no Workspace; its directory name stands in"))
	}
	raw, noText := rawFolders(doc)
	folders, unread := s.folderList(raw)
	w.Folders = folders
	for _, err := range slices.Concat(noText, unread) {
		wrong(err)
	}
}

// oneLine is a name on one line, with its spaces single.
func oneLine(name string) string { return strings.Join(strings.Fields(name), " ") }

// rawFolders reads the list of folders of a document, as written. What is not
// text is named in wrong and left out.
func rawFolders(doc *settingsfile.Document) (raw []string, wrong []error) {
	var items []any
	// The document was read with its folders a list, or none.
	_, _ = doc.Decode(&items, keyFolders)
	for _, item := range items {
		if text, ok := item.(string); ok {
			raw = append(raw, text)
		} else {
			wrong = append(wrong, fmt.Errorf("a folder is not text: %v", item))
		}
	}
	return raw, wrong
}
