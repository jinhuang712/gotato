package workspaces

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

const (
	// rulesFile holds the rules of a Workspace, as in any folder.
	rulesFile = contract.InstructionsFile
	// maxNameRunes bounds a name, which the instruction repeats.
	maxNameRunes = 80
	// maxRulesBytes bounds the rules a change carries and reads back.
	maxRulesBytes = 256 << 10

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
	folders, err := s.checkedFolders(c.Folders)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	id, err := s.makeDir(name)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	err = s.settings(id).Change(func(doc *settingsfile.Document) error { return setSettings(doc, &name, folders) })
	if err != nil {
		return contract.WorkspaceInfo{}, errors.Join(err, os.Remove(filepath.Join(s.root, id)))
	}
	return s.info(id)
}

// cleanName is a name on one line, with its spaces single, or a refusal.
func cleanName(name string) (string, error) {
	name = oneLine(name)
	switch {
	case name == "":
		return "", fail(ErrInvalid, "the name is blank")
	case utf8.RuneCountInString(name) > maxNameRunes:
		return "", fail(ErrInvalid, "the name is longer than %d characters", maxNameRunes)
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
// have changed. A name or a list of folders that is not given stays in the file as
// it is, also when it holds what the reader could not use.
func (s *Store) Change(id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error) {
	if s.root == "" {
		return contract.WorkspaceInfo{}, ErrNoDir
	}
	// Changing the settings of an ID that names none would make its directory.
	if !s.has(id) {
		return contract.WorkspaceInfo{}, fail(ErrNotFound, "%q names no Workspace", id)
	}
	name, folders, err := s.checked(c)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	err = s.settings(id).Change(func(doc *settingsfile.Document) error {
		// [CONCURRENCY] looked at again under the lock, so a Workspace that ended meanwhile does not come back.
		if !s.has(id) {
			return fail(ErrNotFound, "%q names no Workspace", id)
		}
		dir := filepath.Join(s.root, id)
		if err := checkRules(dir, c.Rules); err != nil {
			return err
		}
		if err := setSettings(doc, name, folders); err != nil {
			return err
		}
		return writeRules(dir, c.Rules)
	})
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	return s.info(id)
}

// checked is the name and the folders that c gives, as they are written, or a
// refusal.
func (s *Store) checked(c contract.ChangeWorkspace) (name *string, folders []string, err error) {
	if c.Name != nil {
		clean, err := cleanName(*c.Name)
		if err != nil {
			return nil, nil, err
		}
		name = &clean
	}
	if c.Folders != nil {
		folders, err = s.checkedFolders(*c.Folders)
	}
	return name, folders, err
}

// checkedFolders are the folders a person gave, as they are written and never
// nil, or a refusal that names each bad one.
func (s *Store) checkedFolders(given []string) ([]string, error) {
	list, problems := s.folderList(given)
	if len(problems) > 0 {
		return nil, fail(ErrInvalid, "%s", strings.Join(problems, "; "))
	}
	return paths(list), nil
}

// setSettings puts the name and the folders that are given, which are not nil,
// into doc.
func setSettings(doc *settingsfile.Document, name *string, folders []string) error {
	if name != nil {
		if err := doc.Set(*name, keyName); err != nil {
			return err
		}
	}
	if folders == nil {
		return nil
	}
	return doc.Set(folders, keyFolders)
}

// checkRules refuses a change of the rules that is too long, or that started
// from a text the file no longer holds.
func checkRules(dir string, r *contract.ChangeRules) error {
	if r == nil {
		return nil
	}
	if len(r.Text) > maxRulesBytes {
		return fail(ErrInvalid, "the rules are longer than %d bytes", maxRulesBytes)
	}
	now, err := readRules(dir)
	if err != nil {
		return fail(ErrInvalid, "%v", err)
	}
	// [DATA-LOSS] the Agent changes the rules too, so a change that started from another text would write over its work.
	if now != r.From {
		return fail(ErrConflict, "%s of %s says something else now; read it again before changing it", rulesFile, filepath.Base(dir))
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
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("%s cannot be read: %w", path, err)
	case len(data) > maxRulesBytes:
		return "", fmt.Errorf("%s is longer than %d bytes", path, maxRulesBytes)
	}
	return string(data), nil
}

// Remove ends a Workspace: its workspace.json is renamed, and nothing else
// is touched. The directory is then a plain folder, whose Sessions go on with
// its rules and skills and without its bound folders.
func (s *Store) Remove(id string) error {
	switch {
	case s.root == "":
		return ErrNoDir
	case !s.has(id):
		return fail(ErrNotFound, "%q names no Workspace", id)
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
