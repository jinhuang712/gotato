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
	"github.com/jinhuang712/gotato/harness/internal/filelock"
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

// approvalCommit records the intended final proposal state on disk before the
// target rule file is mutated so a crash between rule commit and queue save
// reconciles deterministically without duplicate writes or bogus dismissals.
type approvalCommit struct {
	Target contract.RuleProposal `json:"target"`
}

type queueEntry struct {
	contract.RuleProposal

	Commit *approvalCommit `json:"commit,omitempty"`
}

type queueDocument struct {
	Proposals []queueEntry `json:"proposals"`
}

// Store persists rule proposals under <DataDir>/rule_proposals.json (or in
// memory when DataDir is empty) and serializes mutations across peer Daemons.
type Store struct {
	dataDir   string
	globalDir string
	rules     *rules.Store
	mu        sync.Mutex
	mem       []queueEntry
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
	var res contract.RuleProposalList
	err := s.withLock(func() error {
		entries, probs := s.readLocked()
		s.reconcileEntriesLocked(entries)
		out := make([]contract.RuleProposal, 0, len(entries))
		for _, entry := range entries {
			if status != "" && entry.Status != status {
				continue
			}
			out = append(out, cloneProposal(entry.RuleProposal))
		}
		slices.SortFunc(out, func(a, b contract.RuleProposal) int {
			return b.CreatedAt.Compare(a.CreatedAt)
		})
		res = contract.RuleProposalList{Proposals: out, Problems: probs}
		return nil
	})
	return res, err
}

// Get returns a single proposal by ID or ErrNotFound.
func (s *Store) Get(id string) (contract.RuleProposal, error) {
	var out contract.RuleProposal
	err := s.withLock(func() error {
		entries, idx, err := s.loadEntryLocked(id)
		if err != nil {
			return err
		}
		if s.reconcileEntryLocked(&entries[idx]) {
			_ = s.writeLocked(entries)
		}
		out = cloneProposal(entries[idx].RuleProposal)
		return nil
	})
	return out, err
}

// Enqueue validates req, checks current rule state on disk to capture its
// revision, deduplicates identical pending proposals, dismisses an older
// pending proposal for the same rule, and persists the item.
func (s *Store) Enqueue(req EnqueueRequest) (contract.RuleProposal, bool, error) {
	candidate, err := buildProposalCandidate(s.rules, s.globalDir, req)
	if err != nil {
		return contract.RuleProposal{}, false, err
	}
	var (
		out   contract.RuleProposal
		dedup bool
	)
	err = s.withLock(func() error {
		out, dedup, err = s.enqueueLocked(candidate)
		return err
	})
	return out, dedup, err
}

func (s *Store) enqueueLocked(candidate contract.RuleProposal) (contract.RuleProposal, bool, error) {
	entries, probs := s.readLocked()
	if len(probs) > 0 && len(entries) == 0 {
		return contract.RuleProposal{}, false, fmt.Errorf("proposals: cannot write corrupt queue: %s", probs[0])
	}
	s.reconcileEntriesLocked(entries)
	for _, existing := range entries {
		if samePendingProposal(existing.RuleProposal, candidate) {
			return cloneProposal(existing.RuleProposal), true, nil
		}
	}
	// Two pending proposals hold the same revision of one rule, so approving either leaves the other in conflict for good.
	for i := range entries {
		if entries[i].Status == contract.ProposalStatusPending && sameRule(entries[i].RuleProposal, candidate) {
			entries[i].Commit = nil
			entries[i].Status = contract.ProposalStatusDismissed
			entries[i].UpdatedAt = candidate.CreatedAt
		}
	}
	entries = append(entries, queueEntry{RuleProposal: candidate})
	if len(entries) > maxStoredItems {
		entries = trimOldSettled(entries, maxStoredItems)
	}
	if err := s.writeLocked(entries); err != nil {
		return contract.RuleProposal{}, false, err
	}
	return cloneProposal(candidate), false, nil
}

// Dismiss marks a pending proposal as dismissed. If an interrupted approval
// already committed the target rule file on disk, Dismiss reconciles the
// proposal to approved and returns ErrConflict instead of dismissing it.
func (s *Store) Dismiss(id string) (contract.RuleProposal, error) {
	var out contract.RuleProposal
	err := s.withLock(func() error {
		entries, idx, err := s.loadEntryLocked(id)
		if err != nil {
			return err
		}
		if s.reconcileEntryLocked(&entries[idx]) {
			if err := s.writeLocked(entries); err != nil {
				return err
			}
		}
		if entries[idx].Status != contract.ProposalStatusPending {
			return fmt.Errorf("%w: proposal %s is already %s", ErrConflict, id, entries[idx].Status)
		}
		entries[idx].Commit = nil
		entries[idx].Status = contract.ProposalStatusDismissed
		entries[idx].UpdatedAt = time.Now().UTC()
		if err := s.writeLocked(entries); err != nil {
			return err
		}
		out = cloneProposal(entries[idx].RuleProposal)
		return nil
	})
	return out, err
}

func (s *Store) withLock(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func (s *Store) loadEntryLocked(id string) ([]queueEntry, int, error) {
	entries, _ := s.readLocked()
	idx := findEntryIndex(entries, id)
	if idx < 0 {
		return nil, -1, ErrNotFound
	}
	return entries, idx, nil
}

func (s *Store) lock() (func(), error) {
	if s.dataDir == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(s.dataDir, queueDirMode); err != nil {
		return nil, fmt.Errorf("proposals: create data dir: %w", err)
	}
	unlock, err := filelock.Acquire(filepath.Join(s.dataDir, lockFileName), queueFileMode)
	if err != nil {
		return nil, fmt.Errorf("proposals: %w", err)
	}
	return unlock, nil
}

func (s *Store) queuePath() string {
	return filepath.Join(s.dataDir, queueFileName)
}

func (s *Store) readLocked() ([]queueEntry, []string) {
	if s.dataDir == "" {
		return cloneEntries(s.mem), nil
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

func (s *Store) writeLocked(entries []queueEntry) error {
	if s.dataDir == "" {
		s.mem = cloneEntries(entries)
		return nil
	}
	encoded, err := json.MarshalIndent(queueDocument{Proposals: entries}, "", "  ")
	if err != nil {
		return fmt.Errorf("proposals: marshal queue: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := fsname.WriteFileAtomic(s.queuePath(), encoded, queueFileMode); err != nil {
		return fmt.Errorf("proposals: %w", err)
	}
	return nil
}

func findEntryIndex(entries []queueEntry, id string) int {
	for i := range entries {
		if entries[i].ID == id {
			return i
		}
	}
	return -1
}

func cloneEntries(entries []queueEntry) []queueEntry {
	if entries == nil {
		return nil
	}
	out := make([]queueEntry, len(entries))
	for i, e := range entries {
		out[i] = cloneEntry(e)
	}
	return out
}

func cloneEntry(e queueEntry) queueEntry {
	e.RuleProposal = cloneProposal(e.RuleProposal)
	if e.Commit != nil {
		cp := cloneProposal(e.Commit.Target)
		e.Commit = &approvalCommit{Target: cp}
	}
	return e
}

func cloneProposal(p contract.RuleProposal) contract.RuleProposal {
	p.Paths = slices.Clone(p.Paths)
	if p.Enabled != nil {
		v := *p.Enabled
		p.Enabled = &v
	}
	if p.ExpectedRevision != nil {
		rev := *p.ExpectedRevision
		p.ExpectedRevision = &rev
	}
	return p
}

func trimOldSettled(entries []queueEntry, limit int) []queueEntry {
	var pending, settled []queueEntry
	for _, e := range entries {
		if e.Status == contract.ProposalStatusPending {
			pending = append(pending, e)
		} else {
			settled = append(settled, e)
		}
	}
	keepSettled := max(limit-len(pending), 0)
	if len(settled) > keepSettled {
		settled = settled[len(settled)-keepSettled:]
	}
	return append(settled, pending...)
}
