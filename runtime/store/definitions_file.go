package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/jinhuang712/gotato/runtime/record"
)

// FileDefinitions is a Definitions store that keeps each document as the file
// <dir>/<kind>/<name>.json, with kind and name encoded by the same rule as the
// FileStore's file names (so keys that differ only by case stay apart on a
// case-insensitive file system). A save replaces the file in one rename, so a
// reader sees the old document or the new one. The file holds the bytes as
// they were written, whether or not they are JSON. Handles on one dir see each
// other's writes.
type FileDefinitions struct {
	dir string
}

// NewFileDefinitions returns a FileDefinitions that keeps its documents under
// dir. It creates dir when it is not there.
func NewFileDefinitions(dir string) (*FileDefinitions, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, err
	}
	kinds, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, kind := range kinds {
		sweepDir(filepath.Join(dir, kind.Name()), tmpPrefix)
	}
	return &FileDefinitions{dir: dir}, nil
}

// pathOf returns the file of (kind, name). A key whose encoded form would make
// a file name longer than maxNameBytes is ErrInvalidID, the FileStore's rule.
func (f *FileDefinitions) pathOf(kind, name string) (string, error) {
	if err := CheckDefinitionKey(kind, name); err != nil {
		return "", err
	}
	if err := errors.Join(checkNameOf(kind), checkNameOf(name)); err != nil {
		return "", err
	}
	return filepath.Join(f.dir, nameOf(kind), nameOf(name)+jsonSuffix), nil
}

// SaveDefinition writes doc to the file of (kind, name), in one step.
func (f *FileDefinitions) SaveDefinition(_ context.Context, kind, name string, doc []byte) error {
	path, err := f.pathOf(kind, name)
	if err != nil {
		return err
	}
	// [DATA-LOSS] a definition is written once and read for good, so it is on disk before the save returns.
	if err := replaceFile(path, doc, (*os.File).Sync); err != nil {
		return err
	}
	return errors.Join(syncDir(filepath.Dir(path)), syncDir(f.dir))
}

// LoadDefinition reads the file of (kind, name), or returns
// record.ErrNotFound.
func (f *FileDefinitions) LoadDefinition(_ context.Context, kind, name string) ([]byte, error) {
	path, err := f.pathOf(kind, name)
	if err != nil {
		return nil, err
	}
	doc, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, record.ErrNotFound
	}
	return doc, err
}

// FileDefinitions implements this Extension, which the compiler checks here.
var _ Definitions = (*FileDefinitions)(nil)
