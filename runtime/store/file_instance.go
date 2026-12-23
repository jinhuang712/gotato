package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

func (f *FileStore) instancePath(id string) string {
	return filepath.Join(f.dir, instancesDir, nameOf(id)+jsonSuffix)
}

// Beat implements Liveness.
func (f *FileStore) Beat(ctx context.Context, row InstanceRow, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkFileID(row.ID); err != nil {
		return err
	}
	f.beatMu.Lock()
	defer f.beatMu.Unlock()
	if f.duringBeat != nil {
		f.duringBeat()
	}
	path := f.instancePath(row.ID)
	if ttl <= 0 {
		// The Instance ends its row: nothing of it is left.
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	current, known, err := readRow(path)
	if err != nil {
		return err
	}
	now := f.now()
	if known && current.expired(now) {
		return ErrExpired
	}
	data, err := json.Marshal(timedRow{Row: row, Expires: now.Add(ttl)})
	if err != nil {
		return err
	}
	// A row is not synced: it is written every few seconds, and the Instance of
	// one that a power cut tore died with the machine.
	return replaceFile(path, data, unsynced)
}

// Instance implements Liveness.
func (f *FileStore) Instance(ctx context.Context, id string) (InstanceState, error) {
	if err := ctx.Err(); err != nil {
		return InstanceState{}, err
	}
	if checkFileID(id) != nil {
		return InstanceState{ID: id}, nil
	}
	current, _, err := readRow(f.instancePath(id))
	if err != nil {
		return InstanceState{}, err
	}
	return current.state(id, f.now()), nil
}

// readRow reads the row at path. known is false when there is none, or when
// what is there is torn: the row is the zero one then. An error means that it
// cannot be told.
func readRow(path string) (row timedRow, known bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return timedRow{}, false, nil
	}
	if err != nil {
		return timedRow{}, false, err
	}
	// [FAILURE-CLASS] a torn row is of an Instance that died with the machine, so it is as good as none, and not an error.
	if json.Unmarshal(data, &row) != nil {
		return timedRow{}, false, nil
	}
	return row, true, nil
}
