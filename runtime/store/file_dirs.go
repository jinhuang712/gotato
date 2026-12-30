package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/runtime/record"
)

// recordDirs is the folder of a FileStore, which has a directory for each Record
// and in it the one of the Record's epoch. FileStore says how they are named.
type recordDirs struct{ dir string }

func (r recordDirs) dirOf(id string) string { return filepath.Join(r.dir, nameOf(id)) }

// logOf is the log of the Record created under id with this epoch, whether or
// not it is there.
func (r recordDirs) logOf(id, epoch string) recordLog {
	return recordLog{filepath.Join(r.dirOf(id), epochName(epoch))}
}

// currentLog finds the log of the Record under id: ErrNotFound when there is
// none.
func (r recordDirs) currentLog(id string) (recordLog, error) {
	dir := r.dirOf(id)
	names, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return recordLog{}, record.ErrNotFound
	}
	if err != nil {
		return recordLog{}, err
	}
	var current recordLog
	for _, name := range names {
		switch path := filepath.Join(dir, name.Name()); {
		case strings.HasPrefix(name.Name(), "."):
		case !name.IsDir():
			return recordLog{}, fmt.Errorf("store: unexpected file %s in the file store", path)
		case current.dir != "":
			return recordLog{}, fmt.Errorf("store: %s holds more than one Record", dir)
		default:
			current.dir = path
		}
	}
	if current.dir == "" {
		return recordLog{}, record.ErrNotFound
	}
	return current, nil
}

// open finds the log of the Record under id and the first positions of its
// writes, in order.
func (r recordDirs) open(id string) (recordLog, []uint64, error) {
	if err := checkFileID(id); err != nil {
		return recordLog{}, nil, err
	}
	log, err := r.currentLog(id)
	if err != nil {
		return recordLog{}, nil, err
	}
	firsts, err := log.writes()
	return log, firsts, err
}
