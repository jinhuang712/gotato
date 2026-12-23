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
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

const (
	// rulesFile holds the rules of a Workspace, as in any folder.
	rulesFile = contract.InstructionsFile
	// maxNameRunes bounds a name, which the instruction repeats.
	maxNameRunes = 80
	// maxRulesBytes bounds the rules a change carries and reads back.
	maxRulesBytes = 256 << 10

	// lockName is the lock of every Workspace, beside their directories.
	lockName = ".workspaces.lock"
	lockMode = 0o600

	rootMode = 0o700
	dirMode  = 0o755
	fileMode = 0o644
)

// lock waits until no other change of a Workspace is under way, and makes the
// directory they are in.
//
// [CONCURRENCY] a change reads a file, changes it and writes it whole; two at once, also in two Daemons, would lose one.
func (s *Store) lock() (release func(), err error) {
	if err := os.MkdirAll(s.root, rootMode); err != nil {
		return nil, fmt.Errorf("workspaces: make %s: %w", s.root, err)
	}
	release, err = filelock.Acquire(filepath.Join(s.root, lockName), lockMode)
	if err != nil {
		return nil, fmt.Errorf("workspaces: %w", err)
	}
	return release, nil
}

// Create makes a Workspace: a directory named for it, with its workspace.json.
func (s *Store) Create(c contract.NewWorkspace) (contract.WorkspaceInfo, error) {
	if s.root == "" {
		return contract.WorkspaceInfo{}, ErrNoDir
	}
	name, err := cleanName(c.Name)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	doc, err := settingsfile.Parse(nil)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	if err := s.setSettings(doc, &name, &c.Folders); err != nil {
		return contract.WorkspaceInfo{}, err
	}
	release, err := s.lock()
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	defer release()
	id, err := s.makeDir(name)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	dir := filepath.Join(s.root, id)
	if err := writeDocument(dir, doc); err != nil {
		return contract.WorkspaceInfo{}, errors.Join(err, os.Remove(dir))
	}
	return s.info(id)
}

// cleanName is a name on one line, with its spaces single, or a refusal.
func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", fail(ErrInvalid, "the name is blank")
	case utf8.RuneCountInString(name) > maxNameRunes:
		return "", fail(ErrInvalid, "the name is longer than %d characters", maxNameRunes)
	}
	return name, nil
}

// checked reads the folders of a change, each once, or refuses the change
// that names one that cannot stand.
func (s *Store) checked(raw []string) ([]Folder, error) {
	folders, problems := s.folderList(raw)
	if len(problems) > 0 {
		return nil, fail(ErrInvalid, "%s", problems[0])
	}
	return folders, nil
}

// makeDir makes the directory of a new Workspace: the name as a directory
// name, with -2, -3 after it when it is taken. Names that differ only in case
// are one, as on the file systems of macOS and Windows.
func (s *Store) makeDir(name string) (string, error) {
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
		// Mkdir fails on a name that exists, however the file system tells names apart.
		err := os.Mkdir(filepath.Join(s.root, id), dirMode)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return id, err
	}
}

// Change changes the name, the folders or the rules of a Workspace, each
// only when c gives it. A change that is refused changes nothing, except that
// the rules are written after the settings.
func (s *Store) Change(id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error) {
	if s.root == "" {
		return contract.WorkspaceInfo{}, ErrNoDir
	}
	release, err := s.lock()
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	defer release()
	w, doc, err := s.open(id)
	if err != nil {
		return contract.WorkspaceInfo{}, err
	}
	// [DATA-LOSS] a workspace.json that does not parse is never written over, so the person's text stays.
	if doc == nil {
		return contract.WorkspaceInfo{}, fail(ErrInvalid, "%s of %s cannot be read; fix it first", contract.WorkspaceFile, id)
	}
	if err := s.apply(w, doc, c); err != nil {
		return contract.WorkspaceInfo{}, err
	}
	return s.info(id)
}

// apply checks the whole change, and then writes it. A name or a folders list
// that is not given stays in the file as it is, also when it holds what the
// reader could not use.
func (s *Store) apply(w Workspace, doc *settingsfile.Document, c contract.ChangeWorkspace) error {
	if err := checkRules(w, c.Rules); err != nil {
		return err
	}
	if err := s.setSettings(doc, c.Name, c.Folders); err != nil {
		return err
	}
	if c.Name != nil || c.Folders != nil {
		if err := writeDocument(w.Dir, doc); err != nil {
			return err
		}
	}
	return writeRules(w.Dir, c.Rules)
}

// setSettings puts the name and the folders that are given into doc, or
// refuses them.
func (s *Store) setSettings(doc *settingsfile.Document, name *string, folders *[]string) error {
	if name != nil {
		clean, err := cleanName(*name)
		if err != nil {
			return err
		}
		if err := doc.Set(clean, keyName); err != nil {
			return err
		}
	}
	if folders != nil {
		list, err := s.checked(*folders)
		if err != nil {
			return err
		}
		return doc.Set(append([]string{}, paths(list)...), keyFolders)
	}
	return nil
}

// checkRules refuses a change of the rules that is too long, or that started
// from a text the file no longer holds.
func checkRules(w Workspace, r *contract.ChangeRules) error {
	if r == nil {
		return nil
	}
	if len(r.Text) > maxRulesBytes {
		return fail(ErrInvalid, "the rules are longer than %d bytes", maxRulesBytes)
	}
	now, err := readRules(w.Dir)
	if err != nil {
		return fail(ErrInvalid, "%v", err)
	}
	// [DATA-LOSS] the Agent changes the rules too, so a change that started from another text would write over its work.
	if now != r.From {
		return fail(ErrConflict, "%s of %s says something else now; read it again before changing it", rulesFile, w.ID)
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
	if s.root == "" {
		return ErrNoDir
	}
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	w, _, err := s.open(id)
	if err != nil {
		return err
	}
	from := filepath.Join(w.Dir, contract.WorkspaceFile)
	if err := os.Rename(from, filepath.Join(w.Dir, contract.WorkspaceRemovedFile)); err != nil {
		return fmt.Errorf("workspaces: remove %s: %w", id, err)
	}
	return nil
}

// writeDocument writes doc as workspace.json of dir.
func writeDocument(dir string, doc *settingsfile.Document) error {
	return writeWhole(filepath.Join(dir, contract.WorkspaceFile), doc.Text())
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
