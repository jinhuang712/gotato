package timeline

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// fileBook keeps the Ledger.
type fileBook struct {
	ledger Ledger
	// changed is where in the Ledger each path that changed stands.
	changed map[string]int
	// seen holds what the Ledger lists once, by its kind and its name.
	seen map[string]bool
}

func newFileBook() fileBook {
	return fileBook{changed: map[string]int{}, seen: map[string]bool{}}
}

// Ledger returns the files read and changed, the tasks started, the skills
// loaded, the sources read and the MCP servers used.
func (s *State) Ledger() Ledger {
	l := s.files.ledger
	return Ledger{
		Changed:     slices.Clone(l.Changed),
		ChangedMore: l.ChangedMore,
		Read:        slices.Clone(l.Read),
		Tasks:       slices.Clone(l.Tasks),
		Skills:      slices.Clone(l.Skills),
		Sources:     slices.Clone(l.Sources),
		MCPServers:  slices.Clone(l.MCPServers),
	}
}

// note adds what a call that ended ok did to the ledger.
func (b *fileBook) note(c *ToolCall) {
	meta := c.Metadata
	if path := workspacePath(meta); path != "" && (c.ToolID == contract.ToolRead || c.ToolID == contract.ToolView) {
		b.once(&b.ledger.Read, "read:", path)
	}
	b.noteChanges(c.ToolID, meta)
	if id := meta[contract.MetaTaskID]; id != "" {
		pid, _ := strconv.Atoi(meta[contract.MetaPID])
		var args contract.BashArgs
		_ = json.Unmarshal(c.Args, &args)
		b.ledger.Tasks = append(b.ledger.Tasks, TaskRef{ID: id, PID: pid, Log: meta[contract.MetaLog], Command: args.Command})
	}
	b.noteExtensions(c)
	b.noteWeb(c)
}

// workspacePath is the file a call worked on, or empty when there is none or it
// is in the Scratchpad, whose files are not of the work.
func workspacePath(meta map[string]string) string {
	if flagged(meta, contract.MetaScratchpad) {
		return ""
	}
	return meta[contract.MetaPath]
}

// flagged reports whether the result of a call says that key holds.
func flagged(meta map[string]string, key string) bool { return meta[key] == "true" }

// noteExtensions adds the skill a call loaded, or the MCP server whose tool it
// was, to the ledger.
func (b *fileBook) noteExtensions(c *ToolCall) {
	if skill := c.Metadata[contract.MetaSkill]; skill != "" {
		b.once(&b.ledger.Skills, "skill:", skill)
	}
	if server, _, ok := contract.MCPToolOf(c.ToolID); ok {
		b.once(&b.ledger.MCPServers, "mcp:", server)
	}
	if c.ToolID == contract.ToolCallTool {
		var args struct {
			Tool string `json:"tool"`
		}
		if json.Unmarshal(c.Args, &args) == nil {
			if server, _, ok := contract.MCPToolOf(args.Tool); ok {
				b.once(&b.ledger.MCPServers, "mcp:", server)
			}
		}
	}
}

// noteWeb adds the page a web fetch read, or the words a web search was made
// with, to the ledger.
func (b *fileBook) noteWeb(c *ToolCall) {
	switch c.ToolID {
	case contract.ToolWebFetch:
		var args contract.WebFetchArgs
		if json.Unmarshal(c.Args, &args) == nil && strings.TrimSpace(args.URL) != "" {
			b.source("page:", Source{Address: pageAddress(args.URL), Title: firstLine(strings.TrimSpace(c.Metadata[contract.MetaTitle]))})
		}
	case contract.ToolWebSearch:
		var args contract.WebSearchArgs
		if json.Unmarshal(c.Args, &args) == nil && strings.TrimSpace(args.Query) != "" {
			b.source("search:", Source{Words: strings.TrimSpace(args.Query)})
		}
	}
}

// source adds a page or a search to the ledger the first time it is seen.
func (b *fileBook) source(kind string, source Source) {
	key := kind + source.Address + source.Words
	if b.seen[key] {
		return
	}
	b.seen[key] = true
	b.ledger.Sources = append(b.ledger.Sources, source)
}

// pageAddress is the address a web fetch was given, read as the tool reads
// it: with https when it names no scheme.
func pageAddress(address string) string {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		return "https://" + address
	}
	return address
}

// Changes returns the file changes of successful calls in committed result
// order, with the same path identity and deletion rules as the live ledger.
func Changes(messages []models.Message) ([]FileChange, int) {
	b := fileBook{changed: map[string]int{}}
	tools := make(map[models.ToolCallID]string)
	for _, m := range messages {
		for _, call := range m.ToolCalls {
			tools[call.ID] = call.ToolID
		}
		if r := m.ToolResult; r != nil && r.Status == models.ToolResultStatusOK {
			b.noteChanges(tools[r.CallID], r.Metadata)
		}
	}
	return b.ledger.Changed, b.ledger.ChangedMore
}

func (b *fileBook) noteChanges(id string, meta map[string]string) {
	// [CONTRACT] only the tool that measured a change can report it to the ledger.
	switch id {
	case contract.ToolWrite, contract.ToolEdit:
		if path := workspacePath(meta); path != "" {
			b.noteChange(path, meta)
		}
	case contract.ToolBash:
		for _, f := range commandChanges(meta) {
			if f.Path != "" {
				b.fileChanged(f, 0, 0)
			}
		}
		more, _ := strconv.Atoi(meta[contract.MetaChangedMore])
		b.ledger.ChangedMore = max(b.ledger.ChangedMore, more)
	}
}

// noteChange adds what a write or an edit did to path to the ledger.
func (b *fileBook) noteChange(path string, meta map[string]string) {
	added, _ := strconv.Atoi(meta[contract.MetaAdded])
	removed, _ := strconv.Atoi(meta[contract.MetaRemoved])
	b.fileChanged(contract.ChangedFile{Path: path, Created: flagged(meta, contract.MetaCreated)}, added, removed)
}

// fileChanged adds one change of a file to the ledger: the lines it added and
// removed, and whether it created or deleted the file.
func (b *fileBook) fileChanged(f contract.ChangedFile, added, removed int) {
	i, ok := b.changed[f.Path]
	if !ok {
		i = len(b.ledger.Changed)
		b.changed[f.Path] = i
		b.ledger.Changed = append(b.ledger.Changed, FileChange{Path: f.Path})
	}
	change := &b.ledger.Changed[i]
	change.Added += added
	change.Removed += removed
	change.Created = change.Created || f.Created
	change.Deleted = f.Deleted
}

// commandChanges is the files a command's result says it changed.
func commandChanges(meta map[string]string) []contract.ChangedFile {
	var files []contract.ChangedFile
	if raw := meta[contract.MetaChanged]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &files)
	}
	return files
}

// once appends value to list the first time it is seen.
func (b *fileBook) once(list *[]string, kind, value string) {
	if b.seen[kind+value] {
		return
	}
	b.seen[kind+value] = true
	*list = append(*list, value)
}
