package window

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

func samePersistedDraft(a, b persistedDraft) bool {
	if a.ID != b.ID || a.Session != b.Session || a.Why != b.Why || a.PendingPID != b.PendingPID || a.Text != b.Text || !a.UpdatedAt.Equal(b.UpdatedAt) || len(a.Files) != len(b.Files) {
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
	kept := removeRescued(disk, removed)
	for _, item := range added {
		kept = mergeOneRescued(kept, item)
	}
	return kept
}

func removeRescued(disk, removed []persistedDraft) []persistedDraft {
	if len(removed) == 0 {
		return disk
	}
	var out []persistedDraft
	used := make([]bool, len(removed))
	for _, item := range disk {
		if !matchedRemoved(item, removed, used) {
			out = append(out, item)
		}
	}
	return out
}

func sameOrImageTrim(a, b persistedDraft) bool {
	return samePersistedDraft(a, b) || isImageTrimOf(a, b) || isImageTrimOf(b, a)
}

func matchedRemoved(diskItem persistedDraft, removed []persistedDraft, used []bool) bool {
	for i, rem := range removed {
		if !used[i] && sameOrImageTrim(diskItem, rem) {
			used[i] = true
			return true
		}
	}
	return false
}

// isImageTrimOf reports whether diskItem is the same rescue entry as rem
// (ignoring a stale dead owner's PendingPID) with zero or more pasted image
// attachments and their marks trimmed by the aggregate disk budget.
func isImageTrimOf(diskItem, rem persistedDraft) bool {
	if diskItem.ID != rem.ID || diskItem.Session != rem.Session || diskItem.Why != rem.Why || !diskItem.UpdatedAt.Equal(rem.UpdatedAt) {
		return false
	}
	stripped, ok := trimmedImageMarks(diskItem.Files, rem.Files)
	if !ok {
		return false
	}
	text := rem.Text
	for _, mark := range stripped {
		text = strings.ReplaceAll(text, mark, "")
	}
	return text == diskItem.Text
}

func trimmedImageMarks(diskFiles, remFiles []contract.Attachment) ([]string, bool) {
	if len(diskFiles) > len(remFiles) {
		return nil, false
	}
	kept := make(map[string]contract.Attachment, len(diskFiles))
	for _, f := range diskFiles {
		kept[f.Label] = f
	}
	var stripped []string
	matched := 0
	for _, f := range remFiles {
		if df, ok := kept[f.Label]; ok {
			if df.Path != f.Path || !bytes.Equal(df.Data, f.Data) {
				return nil, false
			}
			matched++
			continue
		}
		if len(f.Data) == 0 {
			return nil, false
		}
		stripped = append(stripped, f.Mark())
	}
	return stripped, matched == len(diskFiles)
}

func mergeOneRescued(kept []persistedDraft, item persistedDraft) []persistedDraft {
	if item.ID == "" {
		return append(kept, item)
	}
	next, handled := mergeExistingRescued(kept, item)
	if handled {
		return next
	}
	out := slices.DeleteFunc(next, func(other persistedDraft) bool {
		return other.ID == item.ID && item.UpdatedAt.After(other.UpdatedAt)
	})
	return append(out, item)
}

func mergeExistingRescued(kept []persistedDraft, item persistedDraft) ([]persistedDraft, bool) {
	for i, other := range kept {
		if other.ID != item.ID {
			continue
		}
		if item.UpdatedAt.Before(other.UpdatedAt) {
			return kept, true
		}
		if !item.UpdatedAt.Equal(other.UpdatedAt) {
			continue
		}
		if merged, matched := mergeEqualTimeRescued(other, item); matched {
			kept[i] = merged
			return kept, true
		}
	}
	return kept, false
}

func mergeEqualTimeRescued(existing, incoming persistedDraft) (persistedDraft, bool) {
	if samePersistedDraft(existing, incoming) {
		return existing, true
	}
	switch {
	case len(existing.Files) < len(incoming.Files):
		return incoming, isImageTrimOf(existing, incoming)
	case len(incoming.Files) < len(existing.Files):
		return existing, isImageTrimOf(incoming, existing)
	case isImageTrimOf(existing, incoming):
		if incoming.PendingPID == 0 {
			return incoming, true
		}
		return existing, true
	default:
		return persistedDraft{}, false
	}
}

func upgradeRescuedFromDisk(drafts, deleted map[string]persistedDraft, diskRescued []persistedDraft, dismissed map[string]time.Time, added []persistedDraft) ([]persistedDraft, []string) {
	if len(added) == 0 {
		return added, nil
	}
	out := make([]persistedDraft, 0, len(added))
	var dropped []string
	for _, item := range added {
		items, suppress := upgradeOneRescued(drafts, deleted, diskRescued, dismissed, item)
		if suppress {
			dropped = append(dropped, item.ID)
			continue
		}
		out = append(out, items...)
	}
	return out, dropped
}

func upgradeOneRescued(drafts, deleted map[string]persistedDraft, diskRescued []persistedDraft, dismissed map[string]time.Time, item persistedDraft) ([]persistedDraft, bool) {
	sid, ok := strings.CutPrefix(item.ID, "deleted:")
	if !ok {
		return []persistedDraft{item}, false
	}
	onDisk, exists := drafts[sid]
	if !exists {
		return resolveMissingDiskDraft(deleted, diskRescued, dismissed, sid, item)
	}
	if onDisk.UpdatedAt.After(item.UpdatedAt) {
		item.Text, item.Files, item.UpdatedAt = onDisk.Text, onDisk.Files, onDisk.UpdatedAt
		return []persistedDraft{item}, false
	}
	if !onDisk.UpdatedAt.Equal(item.UpdatedAt) {
		return []persistedDraft{item}, false
	}
	alt := item
	alt.Text, alt.Files, alt.UpdatedAt = onDisk.Text, onDisk.Files, onDisk.UpdatedAt
	if merged, matched := mergeEqualTimeRescued(item, alt); matched {
		return []persistedDraft{merged}, false
	}
	return []persistedDraft{item, alt}, false
}

// resolveMissingDiskDraft suppresses a delayed deletion rescue only on positive
// evidence that the same rescue was already dismissed on disk and this build's
// local draft never diverged from its synced baseline. Entries omitted by LRU
// or image caps have no dismissal tombstone and are preserved.
func resolveMissingDiskDraft(deleted map[string]persistedDraft, diskRescued []persistedDraft, dismissed map[string]time.Time, sid string, item persistedDraft) ([]persistedDraft, bool) {
	base, hadBase := deleted[sid]
	if !hadBase || !sameRescuedContent(item, base) {
		return []persistedDraft{item}, false
	}
	if len(rescuedByID(diskRescued, item.ID)) > 0 {
		return nil, false
	}
	if dismissedAt, ok := dismissed[item.ID]; ok && !item.UpdatedAt.After(dismissedAt) {
		return nil, true
	}
	return []persistedDraft{item}, false
}

func updateDismissedRescues(dismissed map[string]time.Time, rescued, removed []persistedDraft) {
	active := map[string]bool{}
	for _, item := range rescued {
		if strings.HasPrefix(item.ID, "deleted:") {
			active[item.ID] = true
			delete(dismissed, item.ID)
		}
	}
	for _, rem := range removed {
		if !strings.HasPrefix(rem.ID, "deleted:") || active[rem.ID] {
			continue
		}
		if prev, exists := dismissed[rem.ID]; !exists || rem.UpdatedAt.After(prev) {
			dismissed[rem.ID] = rem.UpdatedAt
		}
	}
}

func boundDismissed(dismissed map[string]time.Time) map[string]time.Time {
	if len(dismissed) == 0 {
		return nil
	}
	if len(dismissed) <= maxSavedDrafts {
		return dismissed
	}
	type entry struct {
		id string
		at time.Time
	}
	list := make([]entry, 0, len(dismissed))
	for id, at := range dismissed {
		list = append(list, entry{id: id, at: at})
	}
	slices.SortFunc(list, func(a, b entry) int {
		if c := b.at.Compare(a.at); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	out := make(map[string]time.Time, maxSavedDrafts)
	for _, e := range list[:maxSavedDrafts] {
		out[e.id] = e.at
	}
	return out
}

func sameRescuedContent(rescued, draftBase persistedDraft) bool {
	draftBase.ID = rescued.ID
	draftBase.Session = rescued.Session
	draftBase.Why = rescued.Why
	draftBase.PendingPID = rescued.PendingPID
	return sameOrImageTrim(rescued, draftBase)
}

// applyDraftDeletes removes local draft deletions only when disk still matches
// the synced baseline or is older. Newer peer drafts survive normal clears/sends
// untouched and are rescued into Rescued when the conversation itself was deleted.
// It also returns displaced-conflict copies matching cleared/sent baselines so
// sending a previously displaced draft does not offer it again on restart.
func applyDraftDeletes(drafts map[string]persistedDraft, delta draftDelta) ([]persistedDraft, []persistedDraft) {
	var rescued []persistedDraft
	var cleared []persistedDraft
	for id, base := range delta.deleted {
		if entry, ok := applyOneDraftDelete(drafts, id, base, delta); ok {
			rescued = append(rescued, entry)
		}
		if !delta.deletedSessions[id] && !hasRescuedDeletedID(delta.rescuedAdded, id) {
			cleared = append(cleared, displacedDraft(id, base))
		}
	}
	return append(rescued, rescueUnseenDeletedSessions(drafts, delta)...), cleared
}

func applyOneDraftDelete(drafts map[string]persistedDraft, id string, base persistedDraft, delta draftDelta) (persistedDraft, bool) {
	onDisk, exists := drafts[id]
	if !exists {
		return persistedDraft{}, false
	}
	if hasRescuedDeletedID(delta.rescuedAdded, id) || sameOrImageTrim(onDisk, base) || onDisk.UpdatedAt.Before(base.UpdatedAt) {
		delete(drafts, id)
		return persistedDraft{}, false
	}
	if !delta.deletedSessions[id] {
		return persistedDraft{}, false
	}
	delete(drafts, id)
	return deletedSessionRescue(id, onDisk), true
}

func rescueUnseenDeletedSessions(drafts map[string]persistedDraft, delta draftDelta) []persistedDraft {
	var rescued []persistedDraft
	for id := range delta.deletedSessions {
		if _, hadDelete := delta.deleted[id]; hadDelete || hasRescuedDeletedID(delta.rescuedAdded, id) {
			continue
		}
		if onDisk, exists := drafts[id]; exists {
			delete(drafts, id)
			rescued = append(rescued, deletedSessionRescue(id, onDisk))
		}
	}
	return rescued
}

func deletedSessionRescue(id string, onDisk persistedDraft) persistedDraft {
	return persistedDraft{ID: "deleted:" + id, Text: onDisk.Text, Files: onDisk.Files, UpdatedAt: onDisk.UpdatedAt}
}

func hasRescuedDeletedID(items []persistedDraft, sid string) bool {
	want := "deleted:" + sid
	return slices.ContainsFunc(items, func(pd persistedDraft) bool { return pd.ID == want })
}

// applyDraftChanges writes local edits onto drafts while moving any unseen
// concurrent peer draft on the same key into Rescued rather than overwriting it.
// It also returns displaced-conflict copies matching edited baselines so editing
// a previously displaced draft supersedes its old conflict copy.
func applyDraftChanges(drafts map[string]persistedDraft, changed map[string]draftChange) ([]persistedDraft, []persistedDraft) {
	var displaced []persistedDraft
	var superseded []persistedDraft
	for id, ch := range changed {
		if entry, ok := applyOneDraftChange(drafts, id, ch); ok {
			displaced = append(displaced, entry)
		}
		if ch.hasBase {
			superseded = append(superseded, displacedDraft(id, ch.base))
		}
	}
	return displaced, superseded
}

func applyOneDraftChange(drafts map[string]persistedDraft, id string, ch draftChange) (persistedDraft, bool) {
	onDisk, exists := drafts[id]
	if !exists || matchesDraftBaseline(onDisk, ch) {
		drafts[id] = ch.next
		return persistedDraft{}, false
	}
	if sameOrImageTrim(onDisk, ch.next) {
		if len(ch.next.Files) >= len(onDisk.Files) {
			drafts[id] = ch.next
		}
		return persistedDraft{}, false
	}
	if onDisk.UpdatedAt.After(ch.next.UpdatedAt) {
		return displacedDraft(id, ch.next), true
	}
	drafts[id] = ch.next
	return displacedDraft(id, onDisk), true
}

func matchesDraftBaseline(onDisk persistedDraft, ch draftChange) bool {
	return ch.hasBase && (sameOrImageTrim(onDisk, ch.base) || onDisk.UpdatedAt.Before(ch.base.UpdatedAt))
}

// mergeSyncedRescued keeps the local synchronization baseline intact (so
// rescues dismissed by another build are never re-added) while updating only
// IDs explicitly promoted or suppressed as stale during this flush.
func mergeSyncedRescued(local, promoted []persistedDraft, dropped []string) []persistedDraft {
	if len(promoted) == 0 && len(dropped) == 0 {
		return local
	}
	ids := rescuedIDSet(promoted, dropped)
	out := make([]persistedDraft, 0, len(local)+len(promoted))
	for _, item := range local {
		if !ids[item.ID] {
			out = append(out, item)
		}
	}
	return append(out, promoted...)
}

func displacedDraft(id string, pd persistedDraft) persistedDraft {
	return persistedDraft{
		ID:        fmt.Sprintf("conflict:%s:%d", id, pd.UpdatedAt.UnixNano()),
		Why:       displacedDraftWhy,
		Text:      pd.Text,
		Files:     pd.Files,
		UpdatedAt: pd.UpdatedAt,
	}
}

// collectPromotedRescues returns un-bounded merged entries only for "deleted:"
// rescues added in this flush whose merged result differs from the local copy
// (newer revision promoted from disk or equal-timestamp conflict retained), plus
// any peer drafts rescued from active conversations deleted externally.
func collectPromotedRescues(localAdded, extraAdded, mergedRescued []persistedDraft) []persistedDraft {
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
	for _, item := range extraAdded {
		if !strings.HasPrefix(item.ID, "deleted:") || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		promoted = append(promoted, rescuedByID(mergedRescued, item.ID)...)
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
