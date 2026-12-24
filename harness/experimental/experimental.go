// Package experimental keeps the person's switches of the features that are
// still tried out, in the experimental file of the configuration directory.
package experimental

import (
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

	mu sync.Mutex
	// kept are the flags of a Store with no directory; guarded by mu.
	kept contract.ExperimentalFlags
}

// New returns the Store of a configuration directory, or one that keeps the
// flags in memory when globalDir is empty.
func New(globalDir string) *Store {
	return &Store{file: settingsfile.In(globalDir, contract.ExperimentalFile)}
}

// Get is the flags as they stand, and what could not be read of them.
func (s *Store) Get() contract.ExperimentalState {
	if s.file.Path() == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		return contract.ExperimentalState{Flags: s.kept}
	}
	doc, err := s.file.Read()
	if err != nil {
		return contract.ExperimentalState{Problems: []contract.Problem{problem.Of(s.file.Path(), err)}}
	}
	return s.stateOf(doc)
}

// stateOf is the flags a document holds. A flag that is not a boolean is off
// and a problem.
func (s *Store) stateOf(doc *settingsfile.Document) (state contract.ExperimentalState) {
	if _, err := doc.Decode(&state.Flags.Remember, keyRemember); err != nil {
		state.Problems = []contract.Problem{{Path: s.file.Path(), Why: "remember must be boolean"}}
	}
	return state
}

// RememberEnabled reports whether the person turned on remember.
func (s *Store) RememberEnabled() bool {
	return s.Get().Flags.Remember
}

// Set changes the flags that patch gives, and returns the state after it.
func (s *Store) Set(patch contract.SetExperimental) (state contract.ExperimentalState, err error) {
	if s.file.Path() == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		if patch.Remember != nil {
			s.kept.Remember = *patch.Remember
		}
		return contract.ExperimentalState{Flags: s.kept}, nil
	}
	err = s.file.Change(func(doc *settingsfile.Document) error {
		if patch.Remember != nil {
			if err := doc.Set(*patch.Remember, keyRemember); err != nil {
				return err
			}
		}
		state = s.stateOf(doc)
		return nil
	})
	return state, err
}
