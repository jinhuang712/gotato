package timeline

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Recap is the tool call recap the model wrote in the call, or "".
func (t *ToolCall) Recap() string {
	var args contract.ToolCallRecapArgs
	if json.Unmarshal(t.Args, &args) != nil {
		return ""
	}
	return args.ToolCallRecap
}

// toolCalled makes the pending Item of one call a reply asked for. A call of
// update_session makes none: its report waits for the tool to accept it.
func (s *State) toolCalled(c models.ToolCall, at time.Time) {
	if c.ToolID == contract.ToolUpdateSession {
		s.reports[c.ID] = c.Arguments
		return
	}
	item := &Item{Kind: ItemTool, At: at, Tool: &ToolCall{
		CallID:  c.ID,
		ToolID:  c.ToolID,
		Args:    c.Arguments,
		Summary: s.handedAs(summary(c.ToolID, c.Arguments)),
		State:   ToolPending,
	}}
	if skill, ok := contract.SkillOf(c.ToolID); ok {
		item.Tool.ToolID, item.Tool.Summary = contract.ToolLoadSkill, skill
	}
	s.tools[c.ID] = s.add(item, "tool:"+string(c.ID))
	s.byModel(item)
	s.unended[c.ID] = true
}

// endOpen ends the calls that have neither ended nor got a result when
// their Run ends: no call of a Run that ended is still running. A call that
// was running when its Run ended as interrupted is marked so. A result
// stored after the Run's end still says how its call ended.
func (s *State) endOpen(status core.RunStatus, cause models.ErrorCode) {
	state := ToolFailed
	if status == core.RunStatusCanceled {
		state = ToolCanceled
	}
	for id := range s.unended {
		if item := s.tools[id]; item != nil {
			item.Tool.Interrupted = cause == contract.CauseInterrupted && item.Tool.State == ToolRunning
			item.Tool.State, item.Tool.endedByRun = state, true
		}
	}
	clear(s.unended)
}

func (s *State) toolStarted(e core.ToolStarted) bool {
	s.running[e.CallID] = true
	s.run.ToolCalls++
	item := s.tools[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.State = ToolRunning
	item.Tool.Started = e.Time
	return true
}

func (s *State) toolProgress(e core.ToolProgress) bool {
	item := s.tools[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.Output = tail(item.Tool.Output+e.Text, MaxOutputBytes)
	return true
}

func (s *State) toolEnded(e core.ToolEnded) bool {
	delete(s.running, e.CallID)
	delete(s.unended, e.CallID)
	item := s.tools[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.State = stateOf(e.Status)
	item.Tool.Elapsed = elapsedMS(e.ElapsedMS)
	return true
}

func (s *State) toolResultCommitted(e core.ToolResultCommitted) bool {
	s.noteRequestResult(e)
	delete(s.running, e.CallID)
	delete(s.unended, e.CallID)
	if args, ok := s.reports[e.CallID]; ok {
		delete(s.reports, e.CallID)
		// [CONTRACT] a report shows only once update_session accepted it.
		if e.Status == models.ToolResultStatusOK {
			s.reported(updateOf(args), e.Time)
			return true
		}
		return false
	}
	item := s.tools[e.CallID]
	if item == nil {
		return false
	}
	result := e.Message.ToolResult
	if result == nil {
		result = &models.ToolResult{Status: e.Status}
	}
	item.Text = resultText(e.Message)
	item.Tool.Metadata = maps.Clone(result.Metadata)
	if item.Tool.State == ToolPending || item.Tool.State == ToolRunning || item.Tool.endedByRun {
		item.Tool.State = stateOf(e.Status)
		item.Tool.endedByRun, item.Tool.Interrupted = false, false
	}
	if e.Status == models.ToolResultStatusOK {
		s.note(item.Tool)
	}
	return true
}

// noteRequestResult keeps the committed batch that feeds the next Turn.
func (s *State) noteRequestResult(e core.ToolResultCommitted) {
	t := s.openTurn()
	// [CONTRACT] a late result for an ended Run cannot identify the next request.
	if t == nil || e.RunID != s.run.ID || e.RunID != t.Run || e.Turn != t.Turn {
		return
	}
	origin := &s.nextOrigin
	origin.ToolResults++
	if origin.ToolID != "" && origin.ToolID != contract.ToolUpdateSession {
		return
	}
	// [CONTRACT] a provider may reuse a CallID outside this reply's batch.
	i := slices.IndexFunc(s.clock.calls, func(call models.ToolCall) bool { return call.ID == e.CallID })
	if i < 0 {
		return
	}
	origin.ToolID = s.clock.calls[i].ToolID
	if origin.ToolID == contract.ToolUpdateSession {
		return
	}
	call := s.tools[e.CallID].Tool
	origin.Recap = call.Recap()
	switch origin.ToolID {
	case contract.ToolRead, contract.ToolView, contract.ToolWrite, contract.ToolEdit, contract.ToolLoadSkill:
		origin.Subject = call.Summary
	}
}

func (s *State) toolResultSpilled(e core.ToolResultSpilled) bool {
	item := s.tools[e.CallID]
	if item == nil {
		return false
	}
	item.Tool.Spilled = true
	return true
}

func stateOf(status models.ToolResultStatus) ToolState {
	switch status {
	case models.ToolResultStatusOK:
		return ToolOK
	case models.ToolResultStatusBlocked:
		return ToolBlocked
	case models.ToolResultStatusCanceled:
		return ToolCanceled
	}
	return ToolFailed
}

// resultText returns the text parts of a result, or its public failure text
// when it has none.
func resultText(m models.Message) string {
	if len(m.Parts) == 0 && m.ToolResult != nil {
		m.Parts = m.ToolResult.Content
	}
	text := models.TextOf(m)
	if text == "" && m.ToolResult != nil {
		return m.ToolResult.SafeError
	}
	return text
}

// tail returns the last max bytes of text, cut at a character boundary.
func tail(text string, max int) string {
	if len(text) <= max {
		return text
	}
	text = text[len(text)-max:]
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return text
}

// summary returns the one line a tool Item shows of its arguments.
func summary(toolID string, args []byte) string {
	var a struct {
		Path    string   `json:"path"`
		Command string   `json:"command"`
		Name    string   `json:"name"`
		Query   string   `json:"query"`
		URL     string   `json:"url"`
		Server  string   `json:"server"`
		Names   []string `json:"names"`
		Tool    string   `json:"tool"`
		Prompt  string   `json:"prompt"`
		To      string   `json:"to"`
		Message string   `json:"message"`
		Body    string   `json:"body"`
		ID      string   `json:"id"`
		Session string   `json:"session_id"`
		Action  string   `json:"action"`
	}
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	switch toolID {
	case contract.ToolRead, contract.ToolView, contract.ToolWrite, contract.ToolEdit:
		return a.Path
	case contract.ToolBash:
		return firstLine(a.Command)
	case contract.ToolWebSearch:
		return firstLine(a.Query)
	case contract.ToolWebFetch:
		return firstLine(a.URL)
	case contract.ToolLoadSkill:
		return a.Name
	case contract.ToolMCPSearch:
		return firstLine(cmp.Or(a.Server, a.Query, strings.Join(a.Names, ", ")))
	case contract.ToolCallTool:
		return a.Tool
	case contract.ToolSpawn:
		return firstLine(a.Prompt)
	case contract.ToolSend:
		if a.To != "" {
			return firstLine(a.To + ": " + a.Message)
		}
		return firstLine(a.Message)
	case contract.ToolPeek, contract.ToolControl:
		return firstLine(strings.TrimSpace(a.Action + " " + a.Session))
	case contract.ToolRemember:
		return firstLine(cmp.Or(strings.TrimSpace(a.Body), a.ID))
	}
	return ""
}

// firstLine is the first line of text, at most MaxSummaryRunes of it.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	if utf8.RuneCountInString(line) > MaxSummaryRunes {
		line = string([]rune(line)[:MaxSummaryRunes])
	}
	return line
}

// note adds what a call that ended ok did to the ledger.
func (s *State) note(c *ToolCall) {
	meta := c.Metadata
	path := meta[contract.MetaPath]
	if path != "" && meta[contract.MetaScratchpad] != "true" && (c.ToolID == contract.ToolRead || c.ToolID == contract.ToolView) {
		s.once(&s.ledger.Read, "read:", path)
	}
	s.noteChanges(c.ToolID, meta)
	if id := meta[contract.MetaTaskID]; id != "" {
		pid, _ := strconv.Atoi(meta[contract.MetaPID])
		var args contract.BashArgs
		_ = json.Unmarshal(c.Args, &args)
		s.ledger.Tasks = append(s.ledger.Tasks, TaskRef{ID: id, PID: pid, Log: meta[contract.MetaLog], Command: args.Command})
	}
	s.noteExtensions(c)
	s.noteWeb(c)
}

// noteExtensions adds the skill a call loaded, or the MCP server whose tool it
// was, to the ledger.
func (s *State) noteExtensions(c *ToolCall) {
	if skill := c.Metadata[contract.MetaSkill]; skill != "" {
		s.once(&s.ledger.Skills, "skill:", skill)
	}
	if server, _, ok := contract.MCPToolOf(c.ToolID); ok {
		s.once(&s.ledger.MCPServers, "mcp:", server)
	}
	if c.ToolID == contract.ToolCallTool {
		var args struct {
			Tool string `json:"tool"`
		}
		if json.Unmarshal(c.Args, &args) == nil {
			if server, _, ok := contract.MCPToolOf(args.Tool); ok {
				s.once(&s.ledger.MCPServers, "mcp:", server)
			}
		}
	}
}

// noteWeb adds the page a web fetch read, or the words a web search was made
// with, to the ledger.
func (s *State) noteWeb(c *ToolCall) {
	switch c.ToolID {
	case contract.ToolWebFetch:
		var args contract.WebFetchArgs
		if json.Unmarshal(c.Args, &args) == nil && strings.TrimSpace(args.URL) != "" {
			s.source("page:", Source{Address: pageAddress(args.URL), Title: firstLine(strings.TrimSpace(c.Metadata[contract.MetaTitle]))})
		}
	case contract.ToolWebSearch:
		var args contract.WebSearchArgs
		if json.Unmarshal(c.Args, &args) == nil && strings.TrimSpace(args.Query) != "" {
			s.source("search:", Source{Words: strings.TrimSpace(args.Query)})
		}
	}
}

// source adds a page or a search to the ledger the first time it is seen.
func (s *State) source(kind string, source Source) {
	key := kind + source.Address + source.Words
	if s.seen[key] {
		return
	}
	s.seen[key] = true
	s.ledger.Sources = append(s.ledger.Sources, source)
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
	var s State
	s.changed = make(map[string]int)
	tools := make(map[models.ToolCallID]string)
	for _, m := range messages {
		for _, call := range m.ToolCalls {
			tools[call.ID] = call.ToolID
		}
		if r := m.ToolResult; r != nil && r.Status == models.ToolResultStatusOK {
			s.noteChanges(tools[r.CallID], r.Metadata)
		}
	}
	return s.ledger.Changed, s.ledger.ChangedMore
}

func (s *State) noteChanges(id string, meta map[string]string) {
	// [CONTRACT] only the tool that measured a change can report it to the ledger.
	switch id {
	case contract.ToolWrite, contract.ToolEdit:
		if path := meta[contract.MetaPath]; path != "" && meta[contract.MetaScratchpad] != "true" {
			s.noteChange(path, meta)
		}
	case contract.ToolBash:
		for _, f := range commandChanges(meta) {
			if f.Path != "" {
				s.fileChanged(f, 0, 0)
			}
		}
		more, _ := strconv.Atoi(meta[contract.MetaChangedMore])
		s.ledger.ChangedMore = max(s.ledger.ChangedMore, more)
	}
}

// noteChange adds what a write or an edit did to path to the ledger.
func (s *State) noteChange(path string, meta map[string]string) {
	added, _ := strconv.Atoi(meta[contract.MetaAdded])
	removed, _ := strconv.Atoi(meta[contract.MetaRemoved])
	s.fileChanged(contract.ChangedFile{Path: path, Created: meta[contract.MetaCreated] == "true"}, added, removed)
}

// fileChanged adds one change of a file to the ledger: the lines it added and
// removed, and whether it created or deleted the file.
func (s *State) fileChanged(f contract.ChangedFile, added, removed int) {
	i, ok := s.changed[f.Path]
	if !ok {
		i = len(s.ledger.Changed)
		s.changed[f.Path] = i
		s.ledger.Changed = append(s.ledger.Changed, FileChange{Path: f.Path})
	}
	change := &s.ledger.Changed[i]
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
func (s *State) once(list *[]string, kind, value string) {
	if s.seen[kind+value] {
		return
	}
	s.seen[kind+value] = true
	*list = append(*list, value)
}

// handedAs is the name of the file the person handed over at path, or path
// itself when they handed over none there: a pasted image is kept under a path
// that says nothing to them.
func (s *State) handedAs(path string) string {
	for _, it := range slices.Backward(s.items) {
		for _, f := range it.Files {
			if f.Path == path {
				return f.Plain()
			}
		}
	}
	return path
}
