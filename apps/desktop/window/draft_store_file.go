package window

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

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

func unsentFromPersisted(pd persistedDraft) (unsent, bool) {
	var files []contract.Attachment
	for _, f := range pd.Files {
		if f.Valid() {
			files = append(files, f)
		}
	}
	if strings.TrimSpace(pd.Text) == "" && len(files) == 0 {
		return unsent{}, false
	}
	return unsent{
		text:     pd.Text,
		files:    files,
		why:      cmp.Or(pd.Why, deletedDraftWhy),
		persist:  true,
		rescueID: pd.ID,
		updated:  pd.UpdatedAt,
	}, true
}

func fromPersistedDraft(pd persistedDraft) savedDraft {
	files := map[string]handed{}
	for _, f := range pd.Files {
		if !f.Valid() {
			continue
		}
		files[f.Label] = handed{Attachment: f, key: keyOf(f)}
	}
	text := written(pd.Text, files)
	if len(files) == 0 {
		files = nil
	}
	return savedDraft{text: text, files: files, updated: pd.UpdatedAt}
}

func (ds *draftStore) encodePersisted() persistedDrafts {
	out := persistedDrafts{Version: draftsVersion}
	for id, entry := range ds.bySession {
		if pd, ok := encodeDraftEntry(entry); ok {
			if out.Drafts == nil {
				out.Drafts = map[string]persistedDraft{}
			}
			out.Drafts[id] = pd
		}
	}
	out.Rescued = ds.encodeRescued()
	return out
}

func (ds *draftStore) encodeRescued() []persistedDraft {
	if ds.rescued == nil {
		return nil
	}
	var out []persistedDraft
	for _, m := range ds.rescued() {
		why := m.why
		if why == deletedDraftWhy {
			why = ""
		}
		if pd, ok := boundPersistedEntry(persistedDraft{ID: m.rescueID, Why: why, Text: m.text, Files: m.files, UpdatedAt: m.updated}, nil); ok {
			out = append(out, pd)
		}
	}
	return out
}

func encodeDraftEntry(s savedDraft) (persistedDraft, bool) {
	raw := s.text
	if s.back.edits {
		raw = s.back.kept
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

type draftDelta struct {
	changed        map[string]persistedDraft
	deleted        map[string]bool
	rescuedAdded   []persistedDraft
	rescuedRemoved []persistedDraft
}

func (d draftDelta) empty() bool {
	return len(d.changed) == 0 && len(d.deleted) == 0 && len(d.rescuedAdded) == 0 && len(d.rescuedRemoved) == 0
}

func computeDraftDelta(local persistedDrafts, synced map[string]persistedDraft, syncedRescued []persistedDraft) draftDelta {
	return draftDelta{
		changed:        changedPersistedDrafts(local.Drafts, synced),
		deleted:        deletedPersistedDrafts(local.Drafts, synced),
		rescuedAdded:   diffPersistedSlice(local.Rescued, syncedRescued),
		rescuedRemoved: diffPersistedSlice(syncedRescued, local.Rescued),
	}
}

func changedPersistedDrafts(local, synced map[string]persistedDraft) map[string]persistedDraft {
	var changed map[string]persistedDraft
	for id, pd := range local {
		if prev, ok := synced[id]; !ok || !samePersistedDraft(prev, pd) {
			if changed == nil {
				changed = map[string]persistedDraft{}
			}
			changed[id] = pd
		}
	}
	return changed
}

func deletedPersistedDrafts(local, synced map[string]persistedDraft) map[string]bool {
	var deleted map[string]bool
	for id := range synced {
		if _, ok := local[id]; !ok {
			if deleted == nil {
				deleted = map[string]bool{}
			}
			deleted[id] = true
		}
	}
	return deleted
}

func samePersistedDraft(a, b persistedDraft) bool {
	if a.ID != b.ID || a.Why != b.Why || a.Text != b.Text || !a.UpdatedAt.Equal(b.UpdatedAt) || len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		fa, fb := a.Files[i], b.Files[i]
		if fa.Label != fb.Label || fa.Path != fb.Path || !bytes.Equal(fa.Data, fb.Data) {
			return false
		}
	}
	return true
}

func diffPersistedSlice(have, against []persistedDraft) []persistedDraft {
	var out []persistedDraft
	used := make([]bool, len(against))
	for _, item := range have {
		matched := false
		for i, other := range against {
			if !used[i] && samePersistedDraft(item, other) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, item)
		}
	}
	return out
}

func mergeRescuedSlices(disk, added, removed []persistedDraft) []persistedDraft {
	kept := diffPersistedSlice(disk, removed)
	for _, item := range added {
		kept = mergeOneRescued(kept, item)
	}
	return kept
}

func mergeOneRescued(kept []persistedDraft, item persistedDraft) []persistedDraft {
	if item.ID == "" {
		return append(kept, item)
	}
	at := slices.IndexFunc(kept, func(other persistedDraft) bool { return other.ID == item.ID })
	if at < 0 {
		return append(kept, item)
	}
	if item.UpdatedAt.After(kept[at].UpdatedAt) {
		kept[at] = item
		return kept
	}
	if item.UpdatedAt.Before(kept[at].UpdatedAt) || samePersistedDraft(kept[at], item) {
		return kept
	}
	// Equal timestamps with conflicting text keep both entries rather than discarding either.
	return append(kept, item)
}

// updateDraftsFile locks path.lock, merges delta onto the current drafts.json
// on disk so concurrent Desktop builds cannot clobber each other's drafts,
// re-applies the LRU and aggregate image bounds, and renames atomically.
func updateDraftsFile(path string, delta draftDelta) ([]persistedDraft, error) {
	target, err := prefsTarget(path)
	if err != nil {
		return nil, fmt.Errorf("find drafts file: %w", err)
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, prefsDirMode); err != nil {
		return nil, err
	}
	lockFile, err := os.OpenFile(target+".lock", os.O_RDWR|os.O_CREATE, prefsLockMode)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lockFile.Close() }()
	// [CONCURRENCY] Serialize concurrent Desktop builds sharing drafts.json.
	if err := lockPrefs(lockFile); err != nil {
		return nil, err
	}
	merged, promoted, err := loadAndMergeDrafts(target, delta)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeDraftsFile(target, append(data, '\n')); err != nil {
		return nil, err
	}
	return promoted, nil
}

func loadAndMergeDrafts(target string, delta draftDelta) (persistedDrafts, []persistedDraft, error) {
	disk, ok, err := readDraftsFile(target)
	if err != nil {
		return persistedDrafts{}, nil, err
	}
	drafts := map[string]persistedDraft{}
	if ok {
		maps.Copy(drafts, disk.Drafts)
	}
	added := upgradeRescuedFromDisk(drafts, delta.rescuedAdded)
	for id := range delta.deleted {
		delete(drafts, id)
	}
	maps.Copy(drafts, delta.changed)
	rescued := mergeRescuedSlices(disk.Rescued, added, delta.rescuedRemoved)
	// Compute promotions before boundPersistedDrafts so aggregate disk image caps
	// never strip intact in-memory attachments from live rescues.
	promoted := collectPromotedRescues(delta.rescuedAdded, rescued)
	return boundPersistedDrafts(drafts, rescued), promoted, nil
}

func upgradeRescuedFromDisk(drafts map[string]persistedDraft, added []persistedDraft) []persistedDraft {
	if len(added) == 0 || len(drafts) == 0 {
		return added
	}
	out := make([]persistedDraft, 0, len(added))
	for _, item := range added {
		out = append(out, upgradeOneRescued(drafts, item)...)
	}
	return out
}

func upgradeOneRescued(drafts map[string]persistedDraft, item persistedDraft) []persistedDraft {
	sid, ok := strings.CutPrefix(item.ID, "deleted:")
	if !ok {
		return []persistedDraft{item}
	}
	onDisk, exists := drafts[sid]
	if !exists {
		return []persistedDraft{item}
	}
	if onDisk.UpdatedAt.After(item.UpdatedAt) {
		item.Text, item.Files, item.UpdatedAt = onDisk.Text, onDisk.Files, onDisk.UpdatedAt
		return []persistedDraft{item}
	}
	if onDisk.UpdatedAt.Equal(item.UpdatedAt) {
		alt := item
		alt.Text, alt.Files, alt.UpdatedAt = onDisk.Text, onDisk.Files, onDisk.UpdatedAt
		if !samePersistedDraft(alt, item) {
			return []persistedDraft{item, alt}
		}
	}
	return []persistedDraft{item}
}

// collectPromotedRescues returns un-bounded merged entries only for "deleted:"
// rescues added in this flush whose merged result differs from the local copy
// (newer revision promoted from disk or equal-timestamp conflict retained).
func collectPromotedRescues(localAdded, mergedRescued []persistedDraft) []persistedDraft {
	seen := map[string]bool{}
	var promoted []persistedDraft
	for _, item := range localAdded {
		if !strings.HasPrefix(item.ID, "deleted:") || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		localSet := rescuedByID(localAdded, item.ID)
		mergedSet := rescuedByID(mergedRescued, item.ID)
		if len(localSet) != len(mergedSet) || len(diffPersistedSlice(localSet, mergedSet)) > 0 {
			promoted = append(promoted, mergedSet...)
		}
	}
	return promoted
}

func rescuedByID(items []persistedDraft, id string) []persistedDraft {
	var out []persistedDraft
	for _, item := range items {
		if item.ID == id {
			out = append(out, item)
		}
	}
	return out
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

func boundPersistedDrafts(drafts map[string]persistedDraft, rescued []persistedDraft) persistedDrafts {
	out := persistedDrafts{Version: draftsVersion}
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
	return persistedDraft{ID: pd.ID, Why: pd.Why, Text: text, Files: kept, UpdatedAt: pd.UpdatedAt}, true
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
