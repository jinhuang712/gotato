package timeline

import (
	"encoding/json"
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
)

// FileEditKind says how much of one file change the recorded call can show.
type FileEditKind uint8

const (
	// FileEditUnknown has no recoverable comparison.
	FileEditUnknown FileEditKind = iota
	// FileEditReplace holds the exact fragments of an edit.
	FileEditReplace
	// FileEditCreate holds the whole new file in After.
	FileEditCreate
	// FileEditAppend holds just the appended text in After.
	FileEditAppend
	// FileEditRewrite compares consecutive full writes to a path.
	FileEditRewrite
)

// FileEdit is one recorded change. ReplaceAll applies only to FileEditReplace.
type FileEdit struct {
	Before, After string
	Kind          FileEditKind
	ReplaceAll    bool
}

// FileEdits returns the changes recorded for a Ledger path in call order,
// including those left behind by a rewind. It never reads the working file.
func (s *State) FileEdits(path string) []FileEdit {
	if _, ok := s.files.changed[path]; !ok {
		return nil
	}
	var h fileHistory
	for _, item := range s.past.items {
		c := item.Tool
		if c == nil {
			continue
		}
		switch {
		case c.State == ToolOK && !c.Interrupted:
			h.record(c, path)
		// [DATA-LOSS] a call that was cut, or lost its result, can leave changes without reporting them.
		case c.ToolID == contract.ToolBash && c.State != ToolBlocked,
			c.Interrupted && (c.ToolID == contract.ToolWrite || c.ToolID == contract.ToolEdit):
			h.before = nil
		}
	}
	return h.edits
}

type fileHistory struct {
	edits  []FileEdit
	before *string
}

func (h *fileHistory) record(c *ToolCall, path string) {
	meta := c.Metadata
	switch c.ToolID {
	case contract.ToolWrite, contract.ToolEdit:
		if workspacePath(meta) == path {
			var edit FileEdit
			edit, h.before = c.fileEdit(h.before)
			h.edits = append(h.edits, edit)
		}
	case contract.ToolBash:
		named := slices.ContainsFunc(commandChanges(meta), func(f contract.ChangedFile) bool { return f.Path == path })
		if named {
			h.edits = append(h.edits, FileEdit{Kind: FileEditUnknown})
		}
		// [DATA-LOSS] a truncated command report may have omitted this path.
		if named || meta[contract.MetaChangedMore] != "" {
			h.before = nil
		}
	}
}

// fileEdit returns the change and the complete text available for the next
// write. A fragment alone cannot establish that text.
func (c *ToolCall) fileEdit(before *string) (FileEdit, *string) {
	if c.ToolID == contract.ToolEdit {
		var args struct {
			OldText    string  `json:"old_text"`
			NewText    *string `json:"new_text"`
			ReplaceAll bool    `json:"replace_all"`
		}
		// [DATA-LOSS] only an explicit empty replacement means deletion.
		if json.Unmarshal(c.Args, &args) != nil || args.OldText == "" || args.NewText == nil {
			return FileEdit{}, nil
		}
		return FileEdit{Kind: FileEditReplace, Before: args.OldText, After: *args.NewText, ReplaceAll: args.ReplaceAll}, nil
	}
	var args struct {
		Content *string `json:"content"`
		Append  bool    `json:"append"`
	}
	// [DATA-LOSS] a missing body cannot establish an empty file.
	if json.Unmarshal(c.Args, &args) != nil || args.Content == nil {
		return FileEdit{}, nil
	}
	switch {
	case flagged(c.Metadata, contract.MetaCreated):
		return FileEdit{Kind: FileEditCreate, After: *args.Content}, args.Content
	case args.Append:
		return FileEdit{Kind: FileEditAppend, After: *args.Content}, nil
	case before != nil:
		return FileEdit{Kind: FileEditRewrite, Before: *before, After: *args.Content}, args.Content
	default:
		return FileEdit{}, args.Content
	}
}
