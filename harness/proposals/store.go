package proposals

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/fsname"
	"github.com/jinhuang712/gotato/harness/rules"
)

const (
	queueDirMode   = 0o700
	queueFileMode  = 0o600
	queueFileName  = "rule_proposals.json"
	lockFileName   = ".rule_proposals.lock"
	maxStoredItems = 500
)

type queueDocument struct {
	Proposals []contract.RuleProposal `json:"proposals"`
}

// Store persists rule proposals under <DataDir>/rule_proposals.json (or in
// memory when DataDir is empty) and serializes mutations across peer Daemons.
type Store struct {
	dataDir   string
	globalDir string
	rules     *rules.Store
	mu        sync.Mutex
	mem       []contract.RuleProposal
}

// New returns a Store persisting to dataDir and writing approved rules via ruleStore.
func New(dataDir, globalDir string, ruleStore *rules.Store) *Store {
	if ruleStore == nil {
		ruleStore = rules.NewStore()
	}
	return &Store{dataDir: dataDir, globalDir: globalDir, rules: ruleStore}
}

// List returns stored proposals newest first, optionally filtered by status.
func (s *Store) List(status string) (contract.RuleProposalList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return contract.RuleProposalList{}, err
	}
	defer unlock()

	items, probs := s.readLocked()
	out := make([]contract.RuleProposal, 0, len(items))
	for _, p := range items {
		if status != "" && p.Status != status {
			continue
		}
		out = append(out, cloneProposal(p))
	}
	slices.SortFunc(out, func(a, b contract.RuleProposal) int {
		return b.CreatedAt.Compare(a.CreatedAt)
	})
	return contract.RuleProposalList{Proposals: out, Problems: probs}, nil
}

// Get returns a single proposal by ID or ErrNotFound.
func (s *Store) Get(id string) (contract.RuleProposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return contract.RuleProposal{}, err
	}
	defer unlock()

	items, _ := s.readLocked()
	for _, p := range items {
		if p.ID == id {
			return cloneProposal(p), nil
		}
	}
	return contract.RuleProposal{}, ErrNotFound
}

// Enqueue validates req, checks current rule state on disk to capture its
// revision, deduplicates identical pending proposals, and persists the item.
func (s *Store) Enqueue(req EnqueueRequest) (contract.RuleProposal, bool, error) {
	candidate, err := buildProposalCandidate(s.rules, s.globalDir, req)
	if err != nil {
		return contract.RuleProposal{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return contract.RuleProposal{}, false, err
	}
	defer unlock()

	items, probs := s.readLocked()
	if len(probs) > 0 && len(items) == 0 {
		return contract.RuleProposal{}, false, fmt.Errorf("proposals: cannot write corrupt queue: %s", probs[0])
	}
	for _, existing := range items {
		if samePendingProposal(existing, candidate) {
			return cloneProposal(existing), true, nil
		}
	}
	items = append(items, candidate)
	if len(items) > maxStoredItems {
		items = trimOldSettled(items, maxStoredItems)
	}
	if err := s.writeLocked(items); err != nil {
		return contract.RuleProposal{}, false, err
	}
	return cloneProposal(candidate), false, nil
}

// Dismiss marks a pending proposal as dismissed.
func (s *Store) Dismiss(id string) (contract.RuleProposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return contract.RuleProposal{}, err
	}
	defer unlock()

	items, _ := s.readLocked()
	idx := findProposalIndex(items, id)
	if idx < 0 {
		return contract.RuleProposal{}, ErrNotFound
	}
	if items[idx].Status != contract.ProposalStatusPending {
		return contract.RuleProposal{}, fmt.Errorf("%w: proposal %s is already %s", ErrConflict, id, items[idx].Status)
	}
	items[idx].Status = contract.ProposalStatusDismissed
	items[idx].UpdatedAt = time.Now().UTC()
	if err := s.writeLocked(items); err != nil {
		return contract.RuleProposal{}, err
	}
	return cloneProposal(items[idx]), nil
}

func (s *Store) lock() (func(), error) {
	if s.dataDir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(s.dataDir, queueDirMode); err != nil {
		return nil, fmt.Errorf("proposals: create data dir: %w", err)
	}
	return lockQueueFile(filepath.Join(s.dataDir, lockFileName))
}

func (s *Store) queuePath() string {
	return filepath.Join(s.dataDir, queueFileName)
}

func (s *Store) readLocked() ([]contract.RuleProposal, []string) {
	if s.dataDir == "" {
		return slices.Clone(s.mem), nil
	}
	path := s.queuePath()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", path, err)}
	}
	var doc queueDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, []string{fmt.Sprintf("%s: invalid JSON: %v", path, err)}
	}
	return doc.Proposals, nil
}

func (s *Store) writeLocked(items []contract.RuleProposal) error {
	if s.dataDir == "" {
		s.mem = slices.Clone(items)
		return nil
	}
	encoded, err := json.MarshalIndent(queueDocument{Proposals: items}, "", "  ")
	if err != nil {
		return fmt.Errorf("proposals: marshal queue: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := fsname.WriteFileAtomic(s.queuePath(), encoded, queueFileMode); err != nil {
		return fmt.Errorf("proposals: %w", err)
	}
	return nil
}

func findProposalIndex(items []contract.RuleProposal, id string) int {
	for i := range items {
		if items[i].ID == id {
			return i
		}
	}
	return -1
}

func cloneProposal(p contract.RuleProposal) contract.RuleProposal {
	p.Paths = slices.Clone(p.Paths)
	if p.ExpectedRevision != nil {
		rev := *p.ExpectedRevision
		p.ExpectedRevision = &rev
	}
	return p
}

func trimOldSettled(items []contract.RuleProposal, limit int) []contract.RuleProposal {
	var pending, settled []contract.RuleProposal
	for _, p := range items {
		if p.Status == contract.ProposalStatusPending {
			pending = append(pending, p)
		} else {
			settled = append(settled, p)
		}
	}
	keepSettled := max(limit-len(pending), 0)
	if len(settled) > keepSettled {
		settled = settled[len(settled)-keepSettled:]
	}
	return append(settled, pending...)
}
