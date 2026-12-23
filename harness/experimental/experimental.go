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
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

const keyRemember = "remember"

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
	flags, probs := readFlags(s.filePath())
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
	path := s.filePath()
	if err := settingsfile.Edit(path, func(text []byte) ([]byte, error) {
		file, err := settingsfile.Parse(text)
		if err != nil {
			return nil, fmt.Errorf("experimental: cannot update corrupt %s: %w", path, err)
		}
		if patch.Remember != nil {
			err = file.Set(*patch.Remember, keyRemember)
		}
		return file.Text(), err
	}); err != nil {
		return contract.ExperimentalState{}, err
	}
	flags, _ := readFlags(path)
	return contract.ExperimentalState{Flags: flags}, nil
}

func (s *Store) filePath() string {
	return filepath.Join(s.dir, contract.ExperimentalFile)
}

func readFlags(path string) (contract.ExperimentalFlags, []string) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return contract.ExperimentalFlags{}, nil
	}
	if err != nil {
		return contract.ExperimentalFlags{}, []string{fmt.Sprintf("%s: %v", path, err)}
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return contract.ExperimentalFlags{}, []string{fmt.Sprintf("%s: invalid JSON object", path)}
	}
	var flags contract.ExperimentalFlags
	var probs []string
	if raw, ok := doc[keyRemember]; ok {
		if err := json.Unmarshal(raw, &flags.Remember); err != nil {
			probs = append(probs, fmt.Sprintf("%s: remember must be boolean", path))
		}
	}
	return flags, probs
}
