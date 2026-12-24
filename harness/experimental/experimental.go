// Package experimental keeps the person's switches of the features that are
// still tried out, in the experimental file of the configuration directory.
package experimental

import (
	"errors"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
	"github.com/jinhuang712/gotato/harness/internal/settingsfile"
)

const keyRemember = "remember"

// Store is the person's flags. It is safe for concurrent use, also by other
// Daemons that share the directory.
type Store struct {
	file settingsfile.File
	last settingsfile.Kept[contract.ExperimentalFlags]

	mu sync.Mutex
	// kept are the flags of a Store with no directory; guarded by mu.
	kept contract.ExperimentalFlags
}

// New returns the Store of a configuration directory, or one that keeps the
// flags in memory when globalDir is empty.
func New(globalDir string) *Store {
	return &Store{file: settingsfile.In(globalDir, contract.ExperimentalFile)}
}

// Get is the flags as they stand, and what is wrong with the file. What the
// file said last holds while it cannot be read, so an edit by hand turns nothing
// off halfway.
func (s *Store) Get() contract.ExperimentalState {
	if s.file.Path() == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		return contract.ExperimentalState{Flags: s.kept}
	}
	now := s.last.Read(s.read)
	state := contract.ExperimentalState{Flags: now.Value}
	if now.Problem != nil {
		state.Problems = []contract.Problem{problem.Of(s.file.Path(), now.Problem)}
	}
	return state
}

// read is the flags the file holds.
func (s *Store) read() (flags contract.ExperimentalFlags, err error) {
	doc, err := s.file.Read()
	if err != nil {
		return flags, err
	}
	if _, err := doc.Decode(&flags.Remember, keyRemember); err != nil {
		return flags, errors.New("remember must be boolean")
	}
	return flags, nil
}

// RememberEnabled reports whether the person turned on remember.
func (s *Store) RememberEnabled() bool {
	return s.Get().Flags.Remember
}

// Set changes the flags that patch gives, and returns the state after it.
func (s *Store) Set(patch contract.SetExperimental) (contract.ExperimentalState, error) {
	if s.file.Path() == "" {
		s.keep(patch)
		return s.Get(), nil
	}
	err := s.file.Change(func(doc *settingsfile.Document) error {
		if patch.Remember == nil {
			return nil
		}
		return doc.Set(*patch.Remember, keyRemember)
	})
	if err != nil {
		return contract.ExperimentalState{}, err
	}
	return s.Get(), nil
}

// keep changes the flags of a Store with no directory.
func (s *Store) keep(patch contract.SetExperimental) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if patch.Remember != nil {
		s.kept.Remember = *patch.Remember
	}
}
