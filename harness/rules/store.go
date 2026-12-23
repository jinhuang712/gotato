package rules

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/harness/internal/filelock"
)

// SaveRequest specifies an atomic create or update of one rule file.
type SaveRequest struct {
	Layer   Layer
	RootDir string
	Slug    string
	Rule    Rule
	// ExpectedRevision enforces optimistic concurrency when non-nil:
	// "" requires the file not to exist yet (non-clobbering create);
	// a non-empty revision must match the raw file SHA-256 on disk or Save returns ErrConflict.
	ExpectedRevision *string
}

// Store reads and writes atomic rule files with cross-process locking and
// symlink-escape protection.
type Store struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewStore returns a new Store for atomic rule files.
func NewStore() *Store {
	return &Store{locks: map[string]*sync.Mutex{}}
}

// Get reads a single atomic rule file and returns the parsed Rule and its raw revision.
func (s *Store) Get(layer Layer, rootDir, slug string) (Rule, string, error) {
	absRoot, err := validateLookupArgs(layer, rootDir, slug)
	if err != nil {
		return Rule{}, "", err
	}
	root, dir, ok, err := openExistingRulesRoot(layer, absRoot)
	if err != nil {
		return Rule{}, "", err
	}
	if !ok {
		return Rule{}, "", ErrNotFound
	}
	defer func() { _ = root.Close() }()

	fileName := slug + ".md"
	path := filepath.Join(dir, fileName)
	data, err := readRegularRuleFile(root, fileName, path)
	if err != nil {
		return Rule{}, "", err
	}
	parsed, err := Parse(string(data))
	if err != nil {
		return Rule{}, "", err
	}
	out := attachRuleMeta(parsed, layer, absRoot, path, slug)
	return out, out.Revision, nil
}

// Save writes an atomic rule file under a cross-process directory lock. What the
// rule does not change of a file that is there stays as the person wrote it.
func (s *Store) Save(req SaveRequest) (Rule, error) {
	absRoot, formatted, err := prepareSave(req)
	if err != nil {
		return Rule{}, err
	}
	root, dir, err := ensureRulesRoot(req.Layer, absRoot)
	if err != nil {
		return Rule{}, err
	}
	defer func() { _ = root.Close() }()

	unlock, err := s.lockRoot(dir, root)
	if err != nil {
		return Rule{}, err
	}
	defer unlock()

	fileName := req.Slug + ".md"
	path := filepath.Join(dir, fileName)
	old, mode, err := readTargetRoot(root, fileName, path, req.ExpectedRevision)
	if err != nil {
		return Rule{}, err
	}
	content := formatted
	if old != nil {
		content = keepWritten(string(old), formatted)
	}
	if len(content) > maxRuleFileBytes {
		return Rule{}, fmt.Errorf("%w: rule exceeds %d bytes", ErrInvalid, maxRuleFileBytes)
	}
	if err := writeAtomicRoot(root, fileName, path, []byte(content), mode); err != nil {
		return Rule{}, err
	}
	return parseSaved(content, req.Layer, absRoot, path, req.Slug)
}

// Delete removes an atomic rule file under a cross-process lock.
func (s *Store) Delete(layer Layer, rootDir, slug string, expectedRevision *string) error {
	absRoot, err := validateLookupArgs(layer, rootDir, slug)
	if err != nil {
		return err
	}
	root, dir, ok, err := openExistingRulesRoot(layer, absRoot)
	if err != nil {
		return err
	}
	if !ok {
		return missingRuleErr(expectedRevision)
	}
	defer func() { _ = root.Close() }()

	unlock, err := s.lockRoot(dir, root)
	if err != nil {
		return err
	}
	defer unlock()
	return deleteLocked(root, slug+".md", filepath.Join(dir, slug+".md"), expectedRevision)
}

// SetEnabled toggles the enabled field of an existing rule atomically. It
// changes no other byte of the file and keeps its permissions, and a rule that
// is in that state already is not written.
func (s *Store) SetEnabled(layer Layer, rootDir, slug string, enabled bool, expectedRevision *string) (Rule, error) {
	absRoot, err := validateLookupArgs(layer, rootDir, slug)
	if err != nil {
		return Rule{}, err
	}
	root, dir, ok, err := openExistingRulesRoot(layer, absRoot)
	if err != nil {
		return Rule{}, err
	}
	if !ok {
		return Rule{}, missingRuleErr(expectedRevision)
	}
	defer func() { _ = root.Close() }()

	unlock, err := s.lockRoot(dir, root)
	if err != nil {
		return Rule{}, err
	}
	defer unlock()
	fileName := slug + ".md"
	return setEnabledLocked(enabledTarget{
		root:             root,
		layer:            layer,
		absRoot:          absRoot,
		fileName:         fileName,
		path:             filepath.Join(dir, fileName),
		slug:             slug,
		enabled:          enabled,
		expectedRevision: expectedRevision,
	})
}

func missingRuleErr(expectedRevision *string) error {
	if expectedRevision != nil && *expectedRevision != "" {
		return fmt.Errorf("%w: rule no longer exists", ErrConflict)
	}
	return ErrNotFound
}

func validateLookupArgs(layer Layer, rootDir, slug string) (string, error) {
	if !ValidateLayer(layer) {
		return "", fmt.Errorf("%w: unsupported layer %q", ErrInvalid, layer)
	}
	if err := ValidSlug(slug); err != nil {
		return "", err
	}
	if strings.TrimSpace(rootDir) == "" {
		return "", fmt.Errorf("%w: empty root directory", ErrInvalid)
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return absRoot, nil
}

func prepareSave(req SaveRequest) (absRoot, formatted string, err error) {
	absRoot, err = validateLookupArgs(req.Layer, req.RootDir, req.Slug)
	if err != nil {
		return "", "", err
	}
	toWrite := req.Rule
	toWrite.Slug = req.Slug
	if toWrite.Priority == "" {
		toWrite.Priority = PriorityNormal
	}
	formatted, err = Format(toWrite)
	if err != nil {
		return "", "", err
	}
	return absRoot, formatted, nil
}

// keepWritten is the file old changed to hold the rule of formatted, or
// formatted itself when that cannot be done.
func keepWritten(old, formatted string) string {
	was, err := Parse(old)
	if err != nil {
		return formatted
	}
	now, err := Parse(formatted)
	if err != nil {
		return formatted
	}
	content, err := rewrite(old, was, now)
	if err != nil {
		return formatted
	}
	// [DATA-LOSS] an edit that does not read back as asked, such as a body that begins with a fence, is written whole.
	if got, err := Parse(content); err != nil || got.Hash != now.Hash {
		return formatted
	}
	return content
}

func parseSaved(formatted string, layer Layer, absRoot, path, slug string) (Rule, error) {
	parsed, err := Parse(formatted)
	if err != nil {
		return Rule{}, err
	}
	return attachRuleMeta(parsed, layer, absRoot, path, slug), nil
}

func deleteLocked(root *os.Root, fileName, displayPath string, expectedRevision *string) error {
	f, _, err := openRegularRuleFile(root, fileName, displayPath)
	if errors.Is(err, ErrNotFound) {
		return missingRuleErr(expectedRevision)
	}
	if err != nil {
		return err
	}
	err = compareExpectedRevisionFile(f, displayPath, expectedRevision)
	_ = f.Close()
	if err != nil {
		return err
	}
	if err := root.Remove(fileName); errors.Is(err, fs.ErrNotExist) {
		return missingRuleErr(expectedRevision)
	} else if err != nil {
		return fmt.Errorf("rules: remove %s: %w", displayPath, err)
	}
	return nil
}

type enabledTarget struct {
	root             *os.Root
	layer            Layer
	absRoot          string
	fileName         string
	path             string
	slug             string
	enabled          bool
	expectedRevision *string
}

func setEnabledLocked(t enabledTarget) (Rule, error) {
	data, mode, err := readRuleFileAndMode(t.root, t.fileName, t.path)
	if errors.Is(err, ErrNotFound) {
		return Rule{}, missingRuleErr(t.expectedRevision)
	}
	if err != nil {
		return Rule{}, err
	}
	if t.expectedRevision != nil && *t.expectedRevision != RawRevision(data) {
		return Rule{}, fmt.Errorf("%w: rule %q changed on disk", ErrConflict, t.slug)
	}
	parsed, err := Parse(string(data))
	if err != nil {
		return Rule{}, err
	}
	if parsed.Enabled == t.enabled {
		return attachRuleMeta(parsed, t.layer, t.absRoot, t.path, t.slug), nil
	}
	content, saved, err := t.patch(string(data))
	if err != nil {
		return Rule{}, err
	}
	if err := writeAtomicRoot(t.root, t.fileName, t.path, []byte(content), mode); err != nil {
		return Rule{}, err
	}
	return saved, nil
}

// patch returns the file of t with the state it asks for, and the rule that
// file reads as.
func (t enabledTarget) patch(data string) (string, Rule, error) {
	was, err := Parse(data)
	if err != nil {
		return "", Rule{}, err
	}
	now := was
	now.Enabled = t.enabled
	content, err := rewrite(data, was, now)
	if err != nil {
		return "", Rule{}, err
	}
	if len(content) > maxRuleFileBytes {
		return "", Rule{}, fmt.Errorf("%w: rule exceeds %d bytes", ErrInvalid, maxRuleFileBytes)
	}
	saved, err := parseSaved(content, t.layer, t.absRoot, t.path, t.slug)
	if err != nil {
		return "", Rule{}, err
	}
	// [DATA-LOSS] an edit that does not read back as asked never replaces the person's file.
	if saved.Enabled != t.enabled {
		return "", Rule{}, fmt.Errorf("%w: cannot set enabled of rule %q to %t", ErrInvalid, t.slug, t.enabled)
	}
	return content, saved, nil
}

// lockRoot acquires both an in-process mutex and an OS file lock inside root so
// concurrent goroutines and separate Daemon processes serialize rule writes.
func (s *Store) lockRoot(dirKey string, root *os.Root) (func(), error) {
	local := s.dirMutex(dirKey)
	// [CONCURRENCY] acquire in-process mutex before OS flock so goroutines within one Daemon serialize deterministically.
	local.Lock()
	lockPath := filepath.Join(dirKey, lockFileName)
	f, err := openLockFileRoot(root, lockPath)
	if err != nil {
		local.Unlock()
		return nil, err
	}
	if err := filelock.Lock(f); err != nil {
		_ = f.Close()
		local.Unlock()
		return nil, fmt.Errorf("rules: lock %s: %w", lockPath, err)
	}
	return func() {
		_ = filelock.Unlock(f)
		_ = f.Close()
		local.Unlock()
	}, nil
}

func (s *Store) dirMutex(dir string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks == nil {
		s.locks = map[string]*sync.Mutex{}
	}
	local := s.locks[dir]
	if local == nil {
		local = &sync.Mutex{}
		s.locks[dir] = local
	}
	return local
}
