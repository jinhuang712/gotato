package rules

import (
	"errors"
	"fmt"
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

// inspectRulesDir validates each path component below absRoot without creating
// missing directories.
func inspectRulesDir(layer Layer, absRoot string) (string, bool, error) {
	if !ValidateLayer(layer) {
		return "", false, fmt.Errorf("%w: unsupported layer %q", ErrInvalid, layer)
	}
	cur := absRoot
	for _, part := range dirParts(layer) {
		cur = filepath.Join(cur, part)
		exists, err := checkDirComponent(cur)
		if err != nil {
			return "", false, err
		}
		if !exists {
			return cur, false, nil
		}
	}
	return cur, true, nil
}

// ensureRulesDir creates missing rule directories while rejecting symlinked
// components along the way.
func ensureRulesDir(layer Layer, absRoot string) (string, error) {
	if !ValidateLayer(layer) {
		return "", fmt.Errorf("%w: unsupported layer %q", ErrInvalid, layer)
	}
	if err := ensureRootExists(layer, absRoot); err != nil {
		return "", err
	}
	cur := absRoot
	for _, part := range dirParts(layer) {
		cur = filepath.Join(cur, part)
		if err := ensureDirComponent(cur); err != nil {
			return "", err
		}
	}
	return cur, nil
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

func checkDirComponent(dir string) (bool, error) {
	// [SECURITY] reject symlinked .gotato or rules directories to prevent reading or writing outside the scope root.
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", dir, err)
	}
	return true, validateDirInfo(dir, info)
}

func ensureDirComponent(dir string) error {
	exists, err := checkDirComponent(dir)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	if err := os.Mkdir(dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("rules: create %s: %w", dir, err)
	}
	_, err = checkDirComponent(dir)
	return err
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

func readRegularRuleFile(path string) ([]byte, error) {
	info, err := checkRegularExists(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxRuleFileBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalid, path, maxRuleFileBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("rules: read %s: %w", path, err)
	}
	return data, nil
}

func checkRegularExists(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("rules: stat %s: %w", path, err)
	}
	// [SECURITY] never read, overwrite, or delete through a symlinked rule file.
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s must not be a symlink", ErrInvalid, path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrInvalid, path)
	}
	return info, nil
}

func checkTargetRevision(path string, expected *string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if expected != nil && *expected != "" {
			return fmt.Errorf("%w: rule no longer exists", ErrConflict)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("rules: stat %s: %w", path, err)
	}
	if err := validateRegularFile(path, info); err != nil {
		return err
	}
	return compareExpectedRevision(path, expected)
}

func validateRegularFile(path string, info fs.FileInfo) error {
	// [SECURITY] never write through a symlinked rule file.
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s must not be a symlink", ErrInvalid, path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrInvalid, path)
	}
	return nil
}

func compareExpectedRevision(path string, expected *string) error {
	if expected == nil {
		return nil
	}
	if *expected == "" {
		return fmt.Errorf("%w: rule already exists", ErrConflict)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("rules: read %s: %w", path, err)
	}
	if RawRevision(data) != *expected {
		return fmt.Errorf("%w: rule changed concurrently", ErrConflict)
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".rule-*.tmp")
	if err != nil {
		return fmt.Errorf("rules: create temp for %s: %w", path, err)
	}
	tempPath := temp.Name()
	_, writeErr := temp.Write(data)
	err = errors.Join(writeErr, temp.Chmod(fileMode), temp.Sync(), temp.Close())
	if err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("rules: write %s: %w", path, err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("rules: rename %s: %w", path, err)
	}
	return nil
}
