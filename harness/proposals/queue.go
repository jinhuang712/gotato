package proposals

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/atomicfile"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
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

// close ends the proposal of e as p, with status.
func (e *queueEntry) close(p contract.RuleProposal, status string) {
	p.Status, p.UpdatedAt = status, time.Now().UTC()
	*e = queueEntry{RuleProposal: p}
}

type queueDocument struct {
	Proposals []queueEntry `json:"proposals"`
}

// queue is the queue as it was read, while its lock is held.
type queue struct {
	store   *Store
	entries []queueEntry
	// recovered are the approvals that were cut off after the rule was written,
	// and that this read ended.
	recovered map[string]recovery
}

// recovery is an approval that a read ended: what was proposed, and the rule that
// was written.
type recovery struct {
	proposed contract.RuleProposal
	rule     rules.Rule
}

// open reads the queue for use while its lock is held.
func (s *Store) open(use func(q *queue) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := s.read()
	if err != nil {
		return err
	}
	q := &queue{store: s, entries: entries, recovered: map[string]recovery{}}
	q.recover()
	return use(q)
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

func (s *Store) path() string { return filepath.Join(s.dataDir, queueFileName) }

// read is what the queue holds, or ErrInvalid when its file cannot be read.
//
// [DATA-LOSS] a file that cannot be read is refused and never written, so what it holds is there for the person.
func (s *Store) read() ([]queueEntry, error) {
	data := s.mem
	if s.dataDir != "" {
		var err error
		data, err = os.ReadFile(s.path())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, unreadable(s.path(), err)
		}
	}
	if data == nil {
		return nil, nil
	}
	var doc queueDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, unreadable(s.path(), fmt.Errorf("invalid JSON: %w", err))
	}
	return doc.Proposals, nil
}

// unreadable refuses the file path of a queue, which it names first, as a problem
// of a file is written.
func unreadable(path string, err error) error {
	return refusal.Of(ErrInvalid, fmt.Sprintf("%s: %s: %v", path, ErrInvalid.Message, err))
}

func (q *queue) write() error {
	encoded, err := json.MarshalIndent(queueDocument{Proposals: q.entries}, "", "  ")
	if err != nil {
		return fmt.Errorf("proposals: marshal queue: %w", err)
	}
	encoded = append(encoded, '\n')
	if q.store.dataDir == "" {
		q.store.mem = encoded
		return nil
	}
	if err := atomicfile.Write(q.store.path(), encoded, queueFileMode); err != nil {
		return fmt.Errorf("proposals: %w", err)
	}
	return nil
}

// recover ends the approvals that were cut off after their rule was written.
func (q *queue) recover() {
	for i := range q.entries {
		entry := &q.entries[i]
		if entry.Commit == nil {
			continue
		}
		target := entry.Commit.Target
		written, ok := q.store.written(target)
		if !ok {
			continue
		}
		q.recovered[entry.ID] = recovery{proposed: entry.RuleProposal, rule: written}
		entry.close(target, contract.ProposalStatusApproved)
	}
	if len(q.recovered) > 0 {
		// A write that fails loses nothing: the next read finds the same and ends it again.
		_ = q.write()
	}
}

// written is the rule that target makes, when it is on disk.
func (s *Store) written(target contract.RuleProposal) (rules.Rule, bool) {
	dir, err := rules.DirFor(target.Scope, s.globalDir, target.Workspace)
	if err != nil {
		return rules.Rule{}, false
	}
	cur, err := dir.Get(target.Slug)
	return cur, err == nil && sameContent(cur, ruleOf(target))
}

func (q *queue) find(id string) (*queueEntry, error) {
	for i := range q.entries {
		if q.entries[i].ID == id {
			return &q.entries[i], nil
		}
	}
	return nil, ErrNotFound
}

// pending is the proposal id, or ErrConflict when it is settled.
func (q *queue) pending(id string) (*queueEntry, error) {
	entry, err := q.find(id)
	if err == nil && entry.Status != contract.ProposalStatusPending {
		return nil, conflict("proposal %s is already %s", id, entry.Status)
	}
	return entry, err
}

// trim drops the oldest settled proposals when there are more than
// maxStoredItems. A pending one is never dropped.
func (q *queue) trim() {
	over := len(q.entries) - maxStoredItems
	q.entries = slices.DeleteFunc(q.entries, func(e queueEntry) bool {
		drop := over > 0 && e.Status != contract.ProposalStatusPending
		if drop {
			over--
		}
		return drop
	})
}
