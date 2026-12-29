package window

import (
	"bytes"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
)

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

func matchedRemoved(diskItem persistedDraft, removed []persistedDraft, used []bool) bool {
	for i, rem := range removed {
		if !used[i] && (samePersistedDraft(diskItem, rem) || isImageTrimOf(diskItem, rem) || isImageTrimOf(rem, diskItem)) {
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
	if diskItem.ID != rem.ID || diskItem.Why != rem.Why || !diskItem.UpdatedAt.Equal(rem.UpdatedAt) {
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
	if !onDisk.UpdatedAt.Equal(item.UpdatedAt) {
		return []persistedDraft{item}
	}
	alt := item
	alt.Text, alt.Files, alt.UpdatedAt = onDisk.Text, onDisk.Files, onDisk.UpdatedAt
	if merged, matched := mergeEqualTimeRescued(item, alt); matched {
		return []persistedDraft{merged}
	}
	return []persistedDraft{item, alt}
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
