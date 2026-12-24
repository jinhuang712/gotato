package workspaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/promptfile"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

const (
	// rulesFile holds the rules of a Workspace, as in any folder.
	rulesFile = contract.InstructionsFile
	// maxNameRunes bounds a name, which the instruction repeats.
	maxNameRunes = 80

	rootMode = 0o700
	dirMode  = 0o755
	fileMode = 0o644
)

// Create makes a Workspace: a directory named for it, with its workspace.json.
func (s *Store) Create(c contract.NewWorkspace) (contract.WorkspaceInfo, error) {
	name, err := cleanName(c.Name)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	folders, wrong := s.folderList(c.Folders)
	if len(wrong) > 0 {
		return contract.WorkspaceInfo{}, refusal.Of(ErrInvalid, "%s", inOneLine(wrong))
	}
	id, err := s.makeDir(name)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	err = s.settings(id).Change(func(doc *settingsfile.Document) error {
		if err := doc.Set(name, keyName); err != nil {
			return err
		}
		return doc.Set(paths(folders), keyFolders)
	})
	if err != nil {
		return contract.WorkspaceInfo{}, errors.Join(err, os.Remove(filepath.Join(s.root, id)))
	}
	return s.info(id)
}

// inOneLine is what each of errs says, on one line.
func inOneLine(errs []error) string {
	said := make([]string, len(errs))
	for i, err := range errs {
		said[i] = err.Error()
	}
	return strings.Join(said, "; ")
}

// cleanName is a name on one line, with its spaces single, or a refusal.
func cleanName(name string) (string, error) {
	name = oneLine(name)
	switch {
	case name == "":
		return "", refusal.Of(ErrInvalid, "the name is blank")
	case utf8.RuneCountInString(name) > maxNameRunes:
		return "", refusal.Of(ErrInvalid, "the name is longer than %d characters", maxNameRunes)
	}
	return name, nil
}

// makeDir makes the directory of a new Workspace: the name as a directory
// name, with -2, -3 after it when it is taken. Names that differ only in case
// are one, as on the file systems of macOS and Windows.
func (s *Store) makeDir(name string) (string, error) {
	if s.root == "" {
		return "", ErrNoDir
	}
	if err := os.MkdirAll(s.root, rootMode); err != nil {
		return "", fmt.Errorf("workspaces: make %s: %w", s.root, err)
	}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return "", fmt.Errorf("workspaces: read %s: %w", s.root, err)
	}
	taken := map[string]bool{}
	for _, entry := range entries {
		taken[strings.ToLower(entry.Name())] = true
	}
	base := idOf(name)
	for n := 1; ; n++ {
		id := base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		if taken[strings.ToLower(id)] {
			continue
		}
		// [CONCURRENCY] Mkdir fails on a name that exists, however the file system tells names apart, so two at once do not make one.
		err := os.Mkdir(filepath.Join(s.root, id), dirMode)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return id, err
	}
}

// Change changes the name, the folders or the rules of a Workspace, each
// only when c gives it. A change that is refused changes nothing. The rules are
// written before the settings, so when the settings cannot be written, the rules
// have changed. What c does not give stays in the file as it is, also when it
// holds what the reader could not use.
func (s *Store) Change(id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error) {
	if s.root == "" {
		return contract.WorkspaceInfo{}, ErrNoDir
	}
	// Changing the settings of an ID that names none would make its directory.
	if !s.has(id) {
		return contract.WorkspaceInfo{}, refusal.Of(ErrNotFound, "%q names no Workspace", id)
	}
	given, err := s.checked(c)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	err = s.settings(id).Change(func(doc *settingsfile.Document) error {
		// [CONCURRENCY] looked at again under the lock, so a Workspace that ended meanwhile does not come back.
		if !s.has(id) {
			return refusal.Of(ErrNotFound, "%q names no Workspace", id)
		}
		dir := filepath.Join(s.root, id)
		if err := checkRules(dir, c.Rules); err != nil {
			return err
		}
		if err := s.changeSettings(doc, given); err != nil {
			return err
		}
		return writeRules(dir, c.Rules)
	})
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	return s.info(id)
}

// settingsChange is a change of a workspace.json that may be made. What is nil
// stays as it is.
type settingsChange struct {
	name        *string
	add, remove *Folder
}

// checked is the change of the settings that c gives, or a refusal.
func (s *Store) checked(c contract.ChangeWorkspace) (settingsChange, error) {
	var out settingsChange
	if c.Name != nil {
		clean, err := cleanName(*c.Name)
		if err != nil {
			return settingsChange{}, err
		}
		out.name = &clean
	}
	for _, one := range []struct {
		given string
		into  **Folder
	}{{c.AddFolder, &out.add}, {c.RemoveFolder, &out.remove}} {
		if one.given == "" {
			continue
		}
		f, err := s.folderOf(one.given)
		if err != nil {
			return settingsChange{}, refusal.Of(ErrInvalid, "%v", err)
		}
		*one.into = &f
	}
	return out, nil
}

// changeSettings puts the change c into doc.
func (s *Store) changeSettings(doc *settingsfile.Document, c settingsChange) error {
	if c.name != nil {
		if err := doc.Set(*c.name, keyName); err != nil {
			return err
		}
	}
	if c.add == nil && c.remove == nil {
		return nil
	}
	var items []json.RawMessage
	if _, err := doc.Decode(&items, keyFolders); err != nil {
		return err
	}
	left := s.changedFolders(items, c)
	if slices.EqualFunc(left, items, slices.Equal[json.RawMessage]) {
		return nil
	}
	return doc.Set(left, keyFolders)
}

// changedFolders are the items of the list of folders as c leaves them.
func (s *Store) changedFolders(items []json.RawMessage, c settingsChange) []json.RawMessage {
	names := func(f *Folder) func(json.RawMessage) bool {
		return func(item json.RawMessage) bool { return s.names(item, *f) }
	}
	left := slices.Clone(items)
	if c.remove != nil {
		left = slices.DeleteFunc(left, names(c.remove))
	}
	if c.add != nil && !slices.ContainsFunc(left, names(c.add)) {
		path, _ := json.Marshal(c.add.Path)
		left = append(left, path)
	}
	return left
}

// names reports whether an item of the list of folders names f, by whatever
// path.
func (s *Store) names(item json.RawMessage, f Folder) bool {
	var path string
	if json.Unmarshal(item, &path) != nil {
		return false
	}
	named, err := s.folderOf(path)
	return err == nil && named.Dir == f.Dir
}

// checkRules refuses a change of the rules that is too long, or that started
// from a text the file no longer holds.
func checkRules(dir string, r *contract.ChangeRules) error {
	if r == nil {
		return nil
	}
	if len(r.Text) > promptfile.MaxBytes {
		return refusal.Of(ErrInvalid, "the rules are longer than %d bytes", promptfile.MaxBytes)
	}
	now, err := readRules(dir)
	if err != nil {
		return refusal.Of(ErrInvalid, "%v", err)
	}
	// [DATA-LOSS] the Agent changes the rules too, so a change that started from another text would write over its work.
	if now != r.From {
		return refusal.Of(ErrConflict, "%s of %s says something else now; read it again before changing it", rulesFile, filepath.Base(dir))
	}
	return nil
}

// writeRules writes the rules of a change; empty text removes the file.
func writeRules(dir string, r *contract.ChangeRules) error {
	if r == nil {
		return nil
	}
	path := filepath.Join(dir, rulesFile)
	if r.Text == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("workspaces: remove %s: %w", path, err)
		}
		return nil
	}
	return writeWhole(path, []byte(r.Text))
}

// readRules is the text of AGENTS.md in dir, empty when there is none.
func readRules(dir string) (string, error) {
	path := filepath.Join(dir, rulesFile)
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s cannot be read: %w", path, problem.FileError{Path: path, Err: err})
	}
	defer func() { _ = f.Close() }()
	text, err := promptfile.Read(f)
	if err != nil {
		return "", fmt.Errorf("%s cannot be read: %w", path, problem.FileError{Path: path, Err: err})
	}
	return text, nil
}

// Remove ends a Workspace: its workspace.json is renamed, and nothing else
// is touched. The directory is then a plain folder, whose Sessions go on with
// its rules and skills and without its bound folders.
func (s *Store) Remove(id string) error {
	switch {
	case s.root == "":
		return ErrNoDir
	case !s.has(id):
		return refusal.Of(ErrNotFound, "%q names no Workspace", id)
	}
	return s.settings(id).SetAside(contract.WorkspaceRemovedFile)
}

// writeWhole writes data to a temporary file beside path and renames it over
// path, so the file is whole or as it was. It keeps the mode the person gave it.
func writeWhole(path string, data []byte) error {
	mode := os.FileMode(fileMode)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := atomicfile.Write(path, data, mode); err != nil {
		return fmt.Errorf("workspaces: write %s: %w", path, err)
	}
	return nil
}
