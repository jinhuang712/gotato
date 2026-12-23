package rules

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// GlobalSubdir is the directory inside GlobalDir holding global atomic rules.
	GlobalSubdir = "rules"
	// WorkspaceParentDir is the hidden Gotato directory inside a workspace or bound folder.
	WorkspaceParentDir = ".gotato"
	// WorkspaceSubdir is the directory inside WorkspaceParentDir holding atomic rules.
	WorkspaceSubdir = "rules"

	lockFileName = ".rules.lock"
	dirMode      = 0o755
	fileMode     = 0o644
	tempFileMode = 0o600
	tempRandSize = 8
	// maxRuleFileBytes bounds a single atomic rule file read during scan/store operations.
	maxRuleFileBytes = 256 << 10
)

// Dir returns the rules directory for layer under rootDir.
func Dir(layer Layer, rootDir string) (string, error) {
	if !ValidateLayer(layer) {
		return "", fmt.Errorf("%w: unsupported layer %q", ErrInvalid, layer)
	}
	if strings.TrimSpace(rootDir) == "" {
		return "", fmt.Errorf("%w: empty root directory", ErrInvalid)
	}
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return "", fmt.Errorf("%w: resolve %q: %v", ErrInvalid, rootDir, err)
	}
	return filepath.Join(append([]string{abs}, dirParts(layer)...)...), nil
}

func dirParts(layer Layer) []string {
	if layer == LayerGlobal {
		return []string{GlobalSubdir}
	}
	return []string{WorkspaceParentDir, WorkspaceSubdir}
}

// openExistingRulesRoot opens a confined os.Root anchored at the rules directory
// below absRoot without creating missing directories, rejecting symlinked components.
func openExistingRulesRoot(layer Layer, absRoot string) (*os.Root, string, bool, error) {
	if !ValidateLayer(layer) {
		return nil, "", false, fmt.Errorf("%w: unsupported layer %q", ErrInvalid, layer)
	}
	cur, err := os.OpenRoot(absRoot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, fmt.Errorf("%s: %w", absRoot, err)
	}
	return walkExistingRoot(cur, absRoot, dirParts(layer))
}

func walkExistingRoot(cur *os.Root, absRoot string, parts []string) (*os.Root, string, bool, error) {
	display := absRoot
	for _, part := range parts {
		display = filepath.Join(display, part)
		next, ok, err := stepExistingDir(cur, part, display)
		_ = cur.Close()
		if err != nil || !ok {
			return nil, display, false, err
		}
		cur = next
	}
	return cur, display, true, nil
}

func stepExistingDir(parent *os.Root, part, display string) (*os.Root, bool, error) {
	// [SECURITY] reject symlinked .gotato or rules components and verify the opened directory identity to prevent TOCTOU escapes.
	info, err := parent.Lstat(part)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", display, err)
	}
	if err := validateDirInfo(display, info); err != nil {
		return nil, false, err
	}
	return openVerifiedSubdir(parent, part, display, info)
}

// ensureRulesRoot creates missing rule directories under absRoot and returns a
// confined os.Root anchored at the final rules directory.
func ensureRulesRoot(layer Layer, absRoot string) (*os.Root, string, error) {
	if !ValidateLayer(layer) {
		return nil, "", fmt.Errorf("%w: unsupported layer %q", ErrInvalid, layer)
	}
	if err := ensureRootExists(layer, absRoot); err != nil {
		return nil, "", err
	}
	cur, err := os.OpenRoot(absRoot)
	if err != nil {
		return nil, "", fmt.Errorf("rules: open %s: %w", absRoot, err)
	}
	display := absRoot
	for _, part := range dirParts(layer) {
		display = filepath.Join(display, part)
		next, err := stepEnsureDir(cur, part, display)
		_ = cur.Close()
		if err != nil {
			return nil, "", err
		}
		cur = next
	}
	return cur, display, nil
}

func stepEnsureDir(parent *os.Root, part, display string) (*os.Root, error) {
	info, err := parent.Lstat(part)
	if errors.Is(err, fs.ErrNotExist) {
		if mkErr := parent.Mkdir(part, dirMode); mkErr != nil && !errors.Is(mkErr, fs.ErrExist) {
			return nil, fmt.Errorf("rules: create %s: %w", display, mkErr)
		}
		info, err = parent.Lstat(part)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", display, err)
	}
	if err := validateDirInfo(display, info); err != nil {
		return nil, err
	}
	next, _, err := openVerifiedSubdir(parent, part, display, info)
	return next, err
}

func openVerifiedSubdir(parent *os.Root, part, display string, lstatInfo fs.FileInfo) (*os.Root, bool, error) {
	next, err := parent.OpenRoot(part)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", display, err)
	}
	opened, err := next.Stat(".")
	if err != nil {
		_ = next.Close()
		return nil, false, fmt.Errorf("%s: %w", display, err)
	}
	if !os.SameFile(lstatInfo, opened) {
		_ = next.Close()
		return nil, false, fmt.Errorf("%w: %s changed concurrently during open", ErrInvalid, display)
	}
	return next, true, nil
}

func ensureRootExists(layer Layer, absRoot string) error {
	info, err := os.Stat(absRoot)
	if errors.Is(err, fs.ErrNotExist) && layer == LayerGlobal {
		if mkErr := os.MkdirAll(absRoot, dirMode); mkErr != nil {
			return fmt.Errorf("rules: create %s: %w", absRoot, mkErr)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: root %s: %v", ErrInvalid, absRoot, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: root %s is not a directory", ErrInvalid, absRoot)
	}
	return nil
}

func validateDirInfo(dir string, info fs.FileInfo) error {
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s must not be a symlink", ErrInvalid, dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrInvalid, dir)
	}
	return nil
}

func openRegularRuleFile(root *os.Root, name, displayPath string) (*os.File, fs.FileInfo, error) {
	// [SECURITY] open relative to the pinned os.Root with O_NOFOLLOW and verify file identity on the opened descriptor.
	linfo, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("rules: stat %s: %w", displayPath, err)
	}
	if err := validateRegularFile(displayPath, linfo); err != nil {
		return nil, nil, err
	}
	f, err := root.OpenFile(name, os.O_RDONLY|oNoFollow, 0)
	if err != nil {
		return nil, nil, classifyOpenRuleErr(displayPath, err)
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("rules: stat %s: %w", displayPath, err)
	}
	if !fi.Mode().IsRegular() || !os.SameFile(linfo, fi) {
		_ = f.Close()
		return nil, nil, fmt.Errorf("%w: %s changed concurrently or is not a regular file", ErrInvalid, displayPath)
	}
	return f, fi, nil
}

func classifyOpenRuleErr(displayPath string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if isSymlinkOpenErr(err) {
		return fmt.Errorf("%w: %s must not be a symlink", ErrInvalid, displayPath)
	}
	return fmt.Errorf("rules: open %s: %w", displayPath, err)
}

func readRegularRuleFile(root *os.Root, name, displayPath string) ([]byte, error) {
	data, _, err := readRuleFileAndMode(root, name, displayPath)
	return data, err
}

// readRuleFileAndMode reads a rule file and the permissions it has.
func readRuleFileAndMode(root *os.Root, name, displayPath string) ([]byte, fs.FileMode, error) {
	f, fi, err := openRegularRuleFile(root, name, displayPath)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	if fi.Size() > maxRuleFileBytes {
		return nil, 0, fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalid, displayPath, maxRuleFileBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRuleFileBytes+1))
	if err != nil {
		return nil, 0, fmt.Errorf("rules: read %s: %w", displayPath, err)
	}
	if len(data) > maxRuleFileBytes {
		return nil, 0, fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalid, displayPath, maxRuleFileBytes)
	}
	return data, fi.Mode().Perm(), nil
}

// readTargetRoot reads the file a Save replaces, checks it against expected, and
// returns the permissions to write it with: its own, or fileMode for a new one,
// whose data is nil.
func readTargetRoot(root *os.Root, name, displayPath string, expected *string) ([]byte, fs.FileMode, error) {
	data, mode, err := readRuleFileAndMode(root, name, displayPath)
	if errors.Is(err, ErrNotFound) {
		if expected != nil && *expected != "" {
			return nil, 0, fmt.Errorf("%w: rule no longer exists", ErrConflict)
		}
		return nil, fileMode, nil
	}
	if err != nil {
		return nil, 0, err
	}
	switch {
	case expected == nil || *expected == RawRevision(data):
		return data, mode, nil
	case *expected == "":
		return nil, 0, fmt.Errorf("%w: rule already exists", ErrConflict)
	}
	return nil, 0, fmt.Errorf("%w: rule changed concurrently", ErrConflict)
}

func compareExpectedRevisionFile(f *os.File, displayPath string, expected *string) error {
	if expected == nil {
		return nil
	}
	if *expected == "" {
		return fmt.Errorf("%w: rule already exists", ErrConflict)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRuleFileBytes+1))
	if err != nil {
		return fmt.Errorf("rules: read %s: %w", displayPath, err)
	}
	if len(data) > maxRuleFileBytes || RawRevision(data) != *expected {
		return fmt.Errorf("%w: rule changed concurrently", ErrConflict)
	}
	return nil
}

func validateRegularFile(path string, info fs.FileInfo) error {
	// [SECURITY] never read, write, or delete through a symlinked rule file.
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s must not be a symlink", ErrInvalid, path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrInvalid, path)
	}
	return nil
}

func openLockFileRoot(root *os.Root, displayPath string) (*os.File, error) {
	// [SECURITY] open .rules.lock inside the confined root with O_NOFOLLOW so an attacker cannot redirect locking through a symlink.
	if info, err := root.Lstat(lockFileName); err == nil {
		if err := validateRegularFile(displayPath, info); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("rules: stat lock %s: %w", displayPath, err)
	}
	f, err := root.OpenFile(lockFileName, os.O_CREATE|os.O_RDWR|oNoFollow, fileMode)
	if err != nil {
		if isSymlinkOpenErr(err) {
			return nil, fmt.Errorf("%w: %s must not be a symlink", ErrInvalid, displayPath)
		}
		return nil, fmt.Errorf("rules: open lock %s: %w", displayPath, err)
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("%w: lock %s is not a regular file", ErrInvalid, displayPath)
	}
	return f, nil
}

// writeAtomicRoot replaces the rule file name with data, with the permissions
// mode, in one rename.
func writeAtomicRoot(root *os.Root, name, displayPath string, data []byte, mode fs.FileMode) error {
	var suffix [tempRandSize]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("rules: temp name for %s: %w", displayPath, err)
	}
	tempName := ".rule-" + hex.EncodeToString(suffix[:]) + ".tmp"
	// [SECURITY] the temp file is the owner's alone until it is written, so nobody else reads a private rule on its way.
	temp, err := root.OpenFile(tempName, os.O_CREATE|os.O_EXCL|os.O_WRONLY|oNoFollow, tempFileMode)
	if err != nil {
		return fmt.Errorf("rules: create temp for %s: %w", displayPath, err)
	}
	_, writeErr := temp.Write(data)
	err = errors.Join(writeErr, temp.Chmod(mode), temp.Sync(), temp.Close())
	if err != nil {
		_ = root.Remove(tempName)
		return fmt.Errorf("rules: write %s: %w", displayPath, err)
	}
	if err := root.Rename(tempName, name); err != nil {
		_ = root.Remove(tempName)
		return fmt.Errorf("rules: rename %s: %w", displayPath, err)
	}
	return nil
}
