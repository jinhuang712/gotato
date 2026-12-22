// Package experimental reads and persists optional experimental feature toggles
// under <GlobalDir>/experimental.json, preserving unknown keys across updates.
package experimental

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
)

const (
	configDirMode  = 0o755
	configFileMode = 0o600
	lockFileName   = ".experimental.lock"
	keyRemember    = "remember"
)

// Store manages the Daemon's experimental feature flags. It is safe for
// concurrent use across goroutines and local peer Daemons sharing GlobalDir.
type Store struct {
	dir string
	mu  sync.Mutex
	mem contract.ExperimentalFlags
}

// New returns a Store rooted at globalDir, or an in-memory Store when globalDir
// is empty.
func New(globalDir string) *Store {
	return &Store{dir: globalDir}
}

// Get returns the current experimental flags and any parse/read problems.
func (s *Store) Get() contract.ExperimentalState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return contract.ExperimentalState{Flags: s.mem}
	}
	flags, _, probs := readFlags(s.filePath())
	return contract.ExperimentalState{Flags: flags, Problems: probs}
}

// EnabledRemember reports whether experimental.remember is currently enabled.
func (s *Store) EnabledRemember() bool {
	return s.Get().Flags.Remember
}

// Set updates the non-nil fields in patch atomically and returns the new state.
func (s *Store) Set(patch contract.SetExperimental) (contract.ExperimentalState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		if patch.Remember != nil {
			s.mem.Remember = *patch.Remember
		}
		return contract.ExperimentalState{Flags: s.mem}, nil
	}
	if err := os.MkdirAll(s.dir, configDirMode); err != nil {
		return contract.ExperimentalState{}, fmt.Errorf("experimental: create dir: %w", err)
	}
	unlock, err := filelock.Acquire(filepath.Join(s.dir, lockFileName), configFileMode)
	if err != nil {
		return contract.ExperimentalState{}, fmt.Errorf("experimental: %w", err)
	}
	defer unlock()

	return s.writeLocked(patch)
}

func (s *Store) writeLocked(patch contract.SetExperimental) (contract.ExperimentalState, error) {
	path := s.filePath()
	flags, doc, probs := readFlags(path)
	if len(probs) > 0 && len(doc) == 0 {
		return contract.ExperimentalState{}, fmt.Errorf("experimental: cannot update corrupt %s: %s", path, probs[0])
	}
	if doc == nil {
		doc = map[string]json.RawMessage{}
	}
	if patch.Remember != nil {
		flags.Remember = *patch.Remember
		raw, _ := json.Marshal(flags.Remember)
		doc[keyRemember] = raw
	}
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return contract.ExperimentalState{}, fmt.Errorf("experimental: marshal: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := fsname.WriteFileAtomic(path, encoded, configFileMode); err != nil {
		return contract.ExperimentalState{}, fmt.Errorf("experimental: %w", err)
	}
	return contract.ExperimentalState{Flags: flags}, nil
}

func (s *Store) filePath() string {
	return filepath.Join(s.dir, contract.ExperimentalFile)
}

func readFlags(path string) (contract.ExperimentalFlags, map[string]json.RawMessage, []string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return contract.ExperimentalFlags{}, nil, nil
	}
	if err != nil {
		return contract.ExperimentalFlags{}, nil, []string{fmt.Sprintf("%s: %v", path, err)}
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return contract.ExperimentalFlags{}, nil, []string{fmt.Sprintf("%s: invalid JSON object", path)}
	}
	var flags contract.ExperimentalFlags
	var probs []string
	if raw, ok := doc[keyRemember]; ok {
		if err := json.Unmarshal(raw, &flags.Remember); err != nil {
			probs = append(probs, fmt.Sprintf("%s: remember must be boolean", path))
		}
	}
	return flags, doc, probs
}
