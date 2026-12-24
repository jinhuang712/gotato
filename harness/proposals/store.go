package proposals

import (
	"errors"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/problem"
)

// Store persists rule proposals under <DataDir>/rule_proposals.json (or in
// memory when DataDir is empty) and serializes mutations across peer Daemons.
type Store struct {
	dataDir   string
	globalDir string

	mu sync.Mutex
	// mem is what the file would hold when there is no DataDir.
	mem []byte
}

// New returns a Store that persists to dataDir and writes the approved global
// rules in globalDir.
func New(dataDir, globalDir string) *Store {
	return &Store{dataDir: dataDir, globalDir: globalDir}
}

// List returns stored proposals newest first, optionally filtered by status. A
// queue that cannot be read is a problem of the list.
func (s *Store) List(status string) (contract.RuleProposalList, error) {
	list := contract.RuleProposalList{Proposals: []contract.RuleProposal{}}
	err := s.open(func(q *queue) error {
		for _, entry := range q.entries {
			if status == "" || entry.Status == status {
				list.Proposals = append(list.Proposals, entry.RuleProposal)
			}
		}
		return nil
	})
	if errors.Is(err, ErrInvalid) {
		list.Problems = []contract.Problem{problem.Of(s.path(), err)}
		return list, nil
	}
	slices.SortFunc(list.Proposals, func(a, b contract.RuleProposal) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	return list, err
}

// Get returns a single proposal by ID or ErrNotFound.
func (s *Store) Get(id string) (contract.RuleProposal, error) {
	var out contract.RuleProposal
	err := s.open(func(q *queue) error {
		entry, err := q.find(id)
		if err == nil {
			out = entry.RuleProposal
		}
		return err
	})
	return out, err
}

// Enqueue checks req against the rule on disk and queues it. An identical
// proposal that is pending is returned instead, with known true, and an older one
// for the same rule is dismissed.
func (s *Store) Enqueue(req EnqueueRequest) (out contract.RuleProposal, known bool, err error) {
	candidate, err := s.candidate(req)
	if err != nil {
		return contract.RuleProposal{}, false, err
	}
	err = s.open(func(q *queue) error {
		out, known, err = q.add(candidate)
		return err
	})
	return out, known, err
}

func (q *queue) add(candidate contract.RuleProposal) (out contract.RuleProposal, known bool, err error) {
	for i := range q.entries {
		entry := &q.entries[i]
		if entry.Status != contract.ProposalStatusPending || !sameRule(entry.RuleProposal, candidate) {
			continue
		}
		if sameChange(entry.RuleProposal, candidate) {
			return entry.RuleProposal, true, nil
		}
		// Both hold the same revision of one rule, so approving either leaves the other in conflict for good.
		entry.close(entry.RuleProposal, contract.ProposalStatusDismissed)
	}
	q.entries = append(q.entries, queueEntry{RuleProposal: candidate})
	q.trim()
	if err := q.write(); err != nil {
		return contract.RuleProposal{}, false, err
	}
	return candidate, false, nil
}

// Dismiss marks a pending proposal as dismissed. One whose approval was cut off
// after its rule was written is approved, and ErrConflict.
func (s *Store) Dismiss(id string) (contract.RuleProposal, error) {
	var out contract.RuleProposal
	err := s.open(func(q *queue) error {
		entry, err := q.pending(id)
		if err != nil {
			return err
		}
		entry.close(entry.RuleProposal, contract.ProposalStatusDismissed)
		if err := q.write(); err != nil {
			return err
		}
		out = entry.RuleProposal
		return nil
	})
	return out, err
}
