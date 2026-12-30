package window

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// draftSync manages on-disk persistence and cross-build delta synchronization
// for drafts.json separately from in-memory per-conversation composer state.
type draftSync struct {
	path            string
	synced          map[string]persistedDraft
	syncedRescued   []persistedDraft
	deletedSessions map[string]bool
	initialRescued  []unsent
	rescued         func() []unsent
	activePending   func() (string, int)
	onRescuedSync   func([]persistedDraft, []string)
	corrupt         bool
	loadProblem     string
	onError         func(string)
	lastErr         string
	hadFile         bool
}

func (s *draftSync) load(bySession map[string]savedDraft) {
	if s.path == "" {
		return
	}
	saved, ok, err := readDraftsFile(s.path)
	if err != nil {
		// [FAILURE-CLASS] Unreadable, corrupt, or newer drafts.json falls back to memory without overwriting it.
		s.corrupt = true
		s.loadProblem = problemOf("Unsent drafts could not be read; keeping drafts in memory without changing the file", err)
		return
	}
	if !ok {
		return
	}
	s.hadFile = true
	s.hydrate(saved, bySession)
}

func (s *draftSync) hydrate(saved persistedDrafts, bySession map[string]savedDraft) {
	for id, pd := range saved.Drafts {
		if entry := fromPersistedDraft(pd); !entry.empty() {
			bySession[id] = entry
			s.synced[id] = pd
		}
	}
	for _, pd := range saved.Rescued {
		if pd.PendingPID > 0 && processAlive(pd.PendingPID) {
			continue
		}
		pd.PendingPID = 0
		if m, ok := unsentFromPersisted(pd); ok {
			s.initialRescued = append(s.initialRescued, m)
			s.syncedRescued = append(s.syncedRescued, pd)
		}
	}
}

func (s *draftSync) markDeletedSession(id string) {
	if s.deletedSessions == nil {
		s.deletedSessions = map[string]bool{}
	}
	s.deletedSessions[id] = true
}

func (s *draftSync) sync(bySession map[string]savedDraft) {
	if s.path == "" || s.corrupt {
		return
	}
	local := s.encode(bySession)
	if len(local.Drafts) == 0 && len(local.Rescued) == 0 && len(s.deletedSessions) == 0 && !s.hadFile {
		return
	}
	delta := computeDraftDelta(local, s.synced, s.syncedRescued, s.deletedSessions)
	if delta.empty() {
		return
	}
	res, err := updateDraftsFile(s.path, delta)
	if err != nil {
		s.reportSaveError(err)
		return
	}
	s.applyResult(local, res)
}

func (s *draftSync) reportSaveError(err error) {
	msg := problemOf("Unsent drafts could not be saved", err)
	if s.onError != nil && msg != s.lastErr {
		s.lastErr = msg
		s.onError(msg)
	}
}

func (s *draftSync) applyResult(local persistedDrafts, res flushOutcome) {
	s.lastErr = ""
	if res.wrote {
		s.hadFile = true
	}
	s.deletedSessions = nil
	s.synced = local.Drafts
	if s.synced == nil {
		s.synced = map[string]persistedDraft{}
	}
	s.syncedRescued = mergeSyncedRescued(local.Rescued, res.promoted, res.dropped)
	if (len(res.promoted) > 0 || len(res.dropped) > 0) && s.onRescuedSync != nil {
		s.onRescuedSync(res.promoted, res.dropped)
	}
}

func readDraftsFile(path string) (persistedDrafts, bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return persistedDrafts{}, false, nil
	}
	if err != nil {
		return persistedDrafts{}, false, err
	}
	var saved persistedDrafts
	if err := json.Unmarshal(data, &saved); err != nil {
		return persistedDrafts{}, false, err
	}
	if saved.Version != 0 && saved.Version != draftsVersion {
		return persistedDrafts{}, false, fmt.Errorf("unsupported version %d", saved.Version)
	}
	return saved, true, nil
}

func (s *draftSync) encode(bySession map[string]savedDraft) persistedDrafts {
	out := persistedDrafts{Version: draftsVersion}
	var pendingID string
	var pendingPID int
	if s.activePending != nil {
		pendingID, pendingPID = s.activePending()
	}
	for id, entry := range bySession {
		if pd, ok := encodeDraftEntry(entry); ok {
			if id == "" && pendingID != "" {
				pd.ID = pendingID
				pd.PendingPID = pendingPID
				out.Rescued = append(out.Rescued, pd)
				continue
			}
			if out.Drafts == nil {
				out.Drafts = map[string]persistedDraft{}
			}
			out.Drafts[id] = pd
		}
	}
	out.Rescued = append(out.Rescued, s.encodeRescued()...)
	return out
}

func (s *draftSync) encodeRescued() []persistedDraft {
	if s.rescued == nil {
		return nil
	}
	var out []persistedDraft
	for _, m := range s.rescued() {
		why := m.why
		switch why {
		case deletedDraftWhy:
			why = ""
		case "":
			why = sentence(failedToSend)
		}
		if pd, ok := boundPersistedEntry(persistedDraft{ID: m.rescueID, Session: m.session, Why: why, PendingPID: m.pendingPID, Text: m.text, Files: m.files, UpdatedAt: m.updated}, nil); ok {
			out = append(out, pd)
		}
	}
	return out
}

func encodeDraftEntry(s savedDraft) (persistedDraft, bool) {
	raw := s.whole()
	if s.back.edits {
		raw = withNotesText(s.back.kept, s.notes, wholePath)
	}
	if strings.TrimSpace(raw) == "" {
		return persistedDraft{}, false
	}
	var files []contract.Attachment
	for _, f := range namedIn(raw, s.files) {
		files = append(files, f.Attachment)
	}
	return boundPersistedEntry(persistedDraft{Text: said(raw), Files: files, UpdatedAt: s.updated}, nil)
}

type draftChange struct {
	next    persistedDraft
	base    persistedDraft
	hasBase bool
}

type draftDelta struct {
	changed         map[string]draftChange
	deleted         map[string]persistedDraft
	deletedSessions map[string]bool
	rescuedAdded    []persistedDraft
	rescuedRemoved  []persistedDraft
}

func (d draftDelta) empty() bool {
	return len(d.changed) == 0 && len(d.deleted) == 0 && len(d.deletedSessions) == 0 && len(d.rescuedAdded) == 0 && len(d.rescuedRemoved) == 0
}

func computeDraftDelta(local persistedDrafts, synced map[string]persistedDraft, syncedRescued []persistedDraft, deletedSessions map[string]bool) draftDelta {
	return draftDelta{
		changed:         changedPersistedDrafts(local.Drafts, synced),
		deleted:         deletedPersistedDrafts(local.Drafts, synced),
		deletedSessions: deletedSessions,
		rescuedAdded:    diffPersistedSlice(local.Rescued, syncedRescued),
		rescuedRemoved:  diffPersistedSlice(syncedRescued, local.Rescued),
	}
}

func changedPersistedDrafts(local, synced map[string]persistedDraft) map[string]draftChange {
	var changed map[string]draftChange
	for id, pd := range local {
		prev, ok := synced[id]
		if !ok || !samePersistedDraft(prev, pd) {
			if changed == nil {
				changed = map[string]draftChange{}
			}
			changed[id] = draftChange{next: pd, base: prev, hasBase: ok}
		}
	}
	return changed
}

func deletedPersistedDrafts(local, synced map[string]persistedDraft) map[string]persistedDraft {
	var deleted map[string]persistedDraft
	for id, prev := range synced {
		if _, ok := local[id]; !ok {
			if deleted == nil {
				deleted = map[string]persistedDraft{}
			}
			deleted[id] = prev
		}
	}
	return deleted
}

type flushOutcome struct {
	promoted []persistedDraft
	dropped  []string
	wrote    bool
}

// updateDraftsFile locks path.lock, merges delta onto the current drafts.json
// on disk so concurrent Desktop builds cannot clobber each other's drafts,
// re-applies the LRU and aggregate image bounds, and renames atomically.
func updateDraftsFile(path string, delta draftDelta) (flushOutcome, error) {
	target, err := prefsTarget(path)
	if err != nil {
		return flushOutcome{}, fmt.Errorf("find drafts file: %w", err)
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return flushOutcome{}, err
	}
	lockFile, err := os.OpenFile(target+".lock", os.O_RDWR|os.O_CREATE, prefsLockMode)
	if err != nil {
		return flushOutcome{}, err
	}
	defer func() { _ = lockFile.Close() }()
	// [CONCURRENCY] Serialize concurrent Desktop builds sharing drafts.json.
	if err := lockPrefs(lockFile); err != nil {
		return flushOutcome{}, err
	}
	merged, res, err := loadAndMergeDrafts(target, delta)
	if err != nil || !res.wrote {
		return res, err
	}
	data, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return flushOutcome{}, err
	}
	if err := writeDraftsFile(target, append(data, '\n')); err != nil {
		return flushOutcome{}, err
	}
	return res, nil
}

func loadAndMergeDrafts(target string, delta draftDelta) (persistedDrafts, flushOutcome, error) {
	disk, ok, err := readDraftsFile(target)
	if err != nil {
		return persistedDrafts{}, flushOutcome{}, err
	}
	drafts := map[string]persistedDraft{}
	dismissed := map[string]time.Time{}
	if ok {
		maps.Copy(drafts, disk.Drafts)
		maps.Copy(dismissed, disk.Dismissed)
	}
	added, dropped := upgradeRescuedFromDisk(drafts, delta.deleted, dismissed, delta.rescuedAdded)
	deletedRescued, clearedConflicts := applyDraftDeletes(drafts, delta)
	displaced, replacedConflicts := applyDraftChanges(drafts, delta.changed)
	if !deltaHasDiskMutation(delta, deletedRescued) {
		return persistedDrafts{}, flushOutcome{}, nil
	}
	allAdded := make([]persistedDraft, 0, len(added)+len(deletedRescued)+len(displaced))
	allAdded = append(allAdded, added...)
	allAdded = append(allAdded, deletedRescued...)
	allAdded = append(allAdded, displaced...)
	allRemoved := make([]persistedDraft, 0, len(delta.rescuedRemoved)+len(clearedConflicts)+len(replacedConflicts))
	allRemoved = append(allRemoved, delta.rescuedRemoved...)
	allRemoved = append(allRemoved, clearedConflicts...)
	allRemoved = append(allRemoved, replacedConflicts...)
	rescued := mergeRescuedSlices(disk.Rescued, allAdded, allRemoved)
	updateDismissedRescues(dismissed, rescued, delta.rescuedRemoved)
	// Compute promotions before boundPersistedDrafts so aggregate disk image caps
	// never strip intact in-memory attachments from live rescues.
	promoted := collectPromotedRescues(delta.rescuedAdded, deletedRescued, rescued)
	return boundPersistedDrafts(drafts, rescued, dismissed), flushOutcome{promoted: promoted, dropped: dropped, wrote: true}, nil
}

func deltaHasDiskMutation(delta draftDelta, deletedRescued []persistedDraft) bool {
	return len(delta.changed) > 0 || len(delta.deleted) > 0 || len(delta.rescuedAdded) > 0 || len(delta.rescuedRemoved) > 0 || len(deletedRescued) > 0
}

type keyedPersisted struct {
	id string
	pd persistedDraft
}

func sortPersistedDrafts(drafts map[string]persistedDraft) []keyedPersisted {
	list := make([]keyedPersisted, 0, len(drafts))
	for id, pd := range drafts {
		list = append(list, keyedPersisted{id: id, pd: pd})
	}
	slices.SortFunc(list, func(a, b keyedPersisted) int {
		if c := b.pd.UpdatedAt.Compare(a.pd.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	if len(list) > maxSavedDrafts {
		list = list[:maxSavedDrafts]
	}
	return list
}

func boundPersistedDrafts(drafts map[string]persistedDraft, rescued []persistedDraft, dismissed map[string]time.Time) persistedDrafts {
	out := persistedDrafts{Version: draftsVersion, Dismissed: boundDismissed(dismissed)}
	imgBudget := maxPersistedTotalBytes
	for _, item := range sortPersistedDrafts(drafts) {
		if bounded, ok := boundPersistedEntry(item.pd, &imgBudget); ok {
			if out.Drafts == nil {
				out.Drafts = map[string]persistedDraft{}
			}
			out.Drafts[item.id] = bounded
		}
	}
	for _, pd := range rescued {
		if bounded, ok := boundPersistedEntry(pd, &imgBudget); ok {
			out.Rescued = append(out.Rescued, bounded)
		}
	}
	return out
}

func boundPersistedEntry(pd persistedDraft, imgBudget *int) (persistedDraft, bool) {
	var kept []contract.Attachment
	text := pd.Text
	for _, f := range pd.Files {
		switch {
		case f.Path != "":
			kept = append(kept, contract.Attachment{Label: f.Label, Path: f.Path})
		case len(f.Data) > 0 && len(f.Data) <= maxPersistedImageBytes && (imgBudget == nil || *imgBudget >= len(f.Data)):
			if imgBudget != nil {
				*imgBudget -= len(f.Data)
			}
			kept = append(kept, contract.Attachment{Label: f.Label, Data: slices.Clone(f.Data)})
		default:
			text = strings.ReplaceAll(text, (contract.Attachment{Label: f.Label}).Mark(), "")
		}
	}
	if len(kept) == 0 && strings.TrimSpace(text) == "" {
		return persistedDraft{}, false
	}
	return persistedDraft{ID: pd.ID, Session: pd.Session, Why: pd.Why, PendingPID: pd.PendingPID, Text: text, Files: kept, UpdatedAt: pd.UpdatedAt}, true
}

func writeDraftsFile(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, filepath.Base(target)+".*")
	if err != nil {
		return err
	}
	_ = tmp.Chmod(draftsFileMode)
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	// [DATA-LOSS] A failed write leaves the old drafts file whole and no temporary file behind.
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
