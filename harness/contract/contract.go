// Package contract names what the harness and its Clients agree on beyond the
// runtime's own contract: the IDs and arguments of the harness's tools, the
// facts a tool result carries, the semantic state an Agent reports, and the
// keys of a Session's metadata. It imports no window and no UI toolkit, so the
// harness, the headless command and the window all read the same names.
package contract

// CauseInterrupted is the cause the runtime ends a Run with when the Instance
// that ran it stopped. A call of such a Run that was running has no result:
// it was interrupted, and nothing says whether it took effect.
const CauseInterrupted = "interrupted"

// The IDs of the environment tools and the protocol tools.
const (
	// ToolRead reads a file.
	ToolRead = "read"
	// ToolWrite creates a file or replaces its content.
	ToolWrite = "write"
	// ToolEdit replaces exact pieces of text in a file.
	ToolEdit = "edit"
	// ToolBash runs a shell command.
	ToolBash = "bash"
	// ToolView shows the model an image file. A model that takes no images
	// is told what the file is, and shown nothing.
	ToolView = "view"
	// ToolWebSearch asks a search service for pages of the web.
	ToolWebSearch = "web_search"
	// ToolWebFetch reads a page of the web.
	ToolWebFetch = "web_fetch"
	// ToolUpdateSession reports the Agent's semantic state.
	ToolUpdateSession = "update_session"
	// ToolLoadSkill loads the body of a skill.
	ToolLoadSkill = "load_skill"
	// ToolMCPSearch lists live MCP servers and inspects full tool schemas without mutating the tool prefix.
	ToolMCPSearch = "mcp_search"
	// ToolCallTool invokes a live MCP tool by qualified name (server.tool) with JSON arguments.
	ToolCallTool = "call_tool"
)

// ScratchpadEnv names the environment variable that holds the path of the
// calling Session's Scratchpad in every command the shell tool runs.
const ScratchpadEnv = "GOTATO_SCRATCHPAD"

// NoticeWorkspaceContext is the kind of the append-only Session notice that
// carries a Session's workspace binding, rules, folder instructions, and skill
// catalog. Clients omit it from chat bubbles so the conversation stays clean.
const NoticeWorkspaceContext = "workspace_context"

// The keys of the facts a tool result carries in its Metadata. Code writes
// them and a Client reads them, so no model token is spent on them.
const (
	// MetaPath is the absolute path a call read or changed.
	MetaPath = "path"
	// MetaScratchpad is "true" when the path lies inside the calling Session's Scratchpad.
	MetaScratchpad = "scratchpad"
	// MetaAdded and MetaRemoved are the lines a change added and removed, in
	// decimal.
	MetaAdded   = "added"
	MetaRemoved = "removed"
	// MetaCreated is "true" when a write created the file.
	MetaCreated = "created"
	// MetaLines is the range of lines a read returned, as "first-last".
	MetaLines = "lines"
	// MetaExitCode is the exit code of a command, in decimal.
	MetaExitCode = "exit_code"
	// MetaTaskID names the background task a command started.
	MetaTaskID = "task_id"
	// MetaPID is the process ID of a background task, in decimal.
	MetaPID = "pid"
	// MetaLog is the path of the file a background task writes its output to.
	MetaLog = "log"
	// MetaTitle is the title a page states, as a fetch read it, on one line.
	// It is left out when the page states none.
	MetaTitle = "title"
	// MetaSkill is the name of the skill a call loaded.
	MetaSkill = "skill"
	// MetaChanged is the files a command created, changed or deleted in the
	// workspace and its bound folders, as a JSON array of ChangedFile.
	MetaChanged = "changed"
	// MetaChangedMore is how many files the command changed beyond those
	// MetaChanged lists, in decimal.
	MetaChangedMore = "changed_more"
)

// ChangedFile is one file a command changed in the workspace, or in a folder a
// named Workspace binds: its absolute path, and whether the command created
// or deleted it. A command's change
// has no line counts, since the file's earlier content was not kept.
type ChangedFile struct {
	Path    string `json:"path"`
	Created bool   `json:"created,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
}

// The keys of a Session's metadata that the harness writes.
const (
	// SessionTitle is the title the sidebar shows.
	SessionTitle = "title"
	// SessionWorkspace is the directory the Session's tools work in. A named
	// Workspace is such a directory: its folders are bound in its
	// workspace.json.
	SessionWorkspace = "workspace"
	// SessionParent is the ID of the Session that spawned this one.
	SessionParent = "parent"
	// SessionVersions is what tells the next Run which rules and skills
	// changed since this one, as the harness encodes it.
	SessionVersions = "versions"
	// SessionForked is set from the fork of a Session to its first Run.
	SessionForked = "forked"
	// SessionFiles names the folder of the files the Session's messages
	// carried, when that is another Session's: the one it was forked from.
	// Without it the folder is named for the Session.
	SessionFiles = "files"
	// SessionMCPTools stores the JSON-encoded upfront active MCP tool specs
	// frozen for a Session until compaction rebases them.
	SessionMCPTools = "mcp_tools"
)

// ToolCallRecapArgs is the argument every built-in tool takes for a tool call
// recap (core.ToolCallRecapArgument): a few words on what the call is for,
// which the runtime takes out before the tool runs and a compaction keeps once
// the call itself is compacted. Calls made together for one purpose share one, in the first.
type ToolCallRecapArgs struct {
	ToolCallRecap string `json:"tool_call_recap,omitempty" description:"What this call is for, kept after the call is compacted: one phrase with no punctuation. Calls made together for one purpose write it in the first"`
}

// ReadArgs are the arguments of ToolRead.
type ReadArgs struct {
	ToolCallRecapArgs
	Path   string `json:"path" description:"Path of the file to read, absolute or relative to the workspace"`
	Offset int    `json:"offset,omitempty" description:"Line to start at, counted from 1"`
	Limit  int    `json:"limit,omitempty" description:"Most lines to return"`
}

// WriteArgs are the arguments of ToolWrite.
type WriteArgs struct {
	ToolCallRecapArgs
	Path    string `json:"path" description:"Path of the file to write, absolute or relative to the workspace"`
	Content string `json:"content" description:"The whole content of the file, or with append the text to add at its end"`
	Append  bool   `json:"append,omitempty" description:"Add content at the end of the file, after its last byte, instead of replacing it; a missing file is created"`
}

// EditArgs are the arguments of ToolEdit: one replacement, as two strings. A
// model writes two strings more reliably than a list of objects or a text of
// its own format, so several replacements are several calls.
type EditArgs struct {
	ToolCallRecapArgs
	Path       string `json:"path" description:"Path of the file to edit, absolute or relative to the workspace"`
	OldText    string `json:"old_text" description:"Text to find, exactly as it is in the file, with its whitespace and line breaks"`
	NewText    string `json:"new_text" description:"Text that replaces old_text"`
	ReplaceAll bool   `json:"replace_all,omitempty" description:"Replace every place old_text is found; without it, old_text must be found once"`
}

// BashArgs are the arguments of ToolBash.
type BashArgs struct {
	ToolCallRecapArgs
	Command    string `json:"command" description:"Shell command to run in the workspace"`
	Timeout    int    `json:"timeout,omitempty" description:"Seconds before the command is stopped"`
	Background bool   `json:"background,omitempty" description:"Start the command as a background task and return at once"`
}

// ViewArgs are the arguments of ToolView: where to look. How the image is
// sent is the tool's to decide.
type ViewArgs struct {
	ToolCallRecapArgs
	Path   string      `json:"path" description:"Image file, absolute or relative to the workspace"`
	Region *ViewRegion `json:"region,omitempty" description:"Part to look at, in percent of the image from its top-left corner. Default: the whole image"`
	// Inspect answers what the call would send, and sends no image.
	Inspect bool `json:"inspect,omitempty" description:"Default: false. Rarely needed, since a view states the same and shows the image. Send no image: answer only the file's format, its size in pixels, and what this call would send"`
}

// ViewRegion is a rectangle of an image in percent of the upright image, from
// its top-left corner: 0 <= Left < Right <= 100 and 0 <= Top < Bottom <= 100.
type ViewRegion struct {
	Left   float64 `json:"left" description:"Left edge, 0 to 100"`
	Top    float64 `json:"top" description:"Top edge, 0 to 100"`
	Right  float64 `json:"right" description:"Right edge, 0 to 100, more than left"`
	Bottom float64 `json:"bottom" description:"Bottom edge, 0 to 100, more than top"`
}

// WebSearchArgs are the arguments of ToolWebSearch.
type WebSearchArgs struct {
	ToolCallRecapArgs
	Query string `json:"query" description:"What to search for, in the words a page about it would use"`
}

// WebFetchArgs are the arguments of ToolWebFetch.
type WebFetchArgs struct {
	ToolCallRecapArgs
	URL string `json:"url" description:"The http or https address to read"`
}

// LoadSkillArgs are the arguments of ToolLoadSkill.
type LoadSkillArgs struct {
	ToolCallRecapArgs
	Name string `json:"name" description:"Name of the skill, as the list of skills gives it"`
}

// MCPSearchArgs are the arguments of ToolMCPSearch.
type MCPSearchArgs struct {
	ToolCallRecapArgs
	Server string   `json:"server,omitempty" description:"MCP server name to inspect all tools and schemas of"`
	Names  []string `json:"names,omitempty" description:"Qualified MCP tool names (server.tool) whose full parameter schemas to return"`
	Query  string   `json:"query,omitempty" description:"Substring to match against MCP tool names and descriptions"`
}

// CallToolArgs are the arguments of ToolCallTool.
type CallToolArgs struct {
	ToolCallRecapArgs
	Tool      string         `json:"tool" description:"Qualified MCP tool name in server.tool form"`
	Arguments map[string]any `json:"arguments,omitempty" description:"JSON object of arguments to pass to the MCP tool"`
}

// StepState is where one step of the Agent's Progress stands.
type StepState string

const (
	// StepPending is a step not started yet.
	StepPending StepState = "pending"
	// StepInProgress is the step the Agent works on.
	StepInProgress StepState = "in_progress"
	// StepDone is a finished step.
	StepDone StepState = "done"
	// StepBlocked is a step the Agent cannot go on with.
	StepBlocked StepState = "blocked"
)

// Step is one line of the Agent's Progress.
type Step struct {
	Label string    `json:"label" description:"A few words that name the step"`
	State StepState `json:"state" enum:"pending,in_progress,done,blocked"`
}

// SessionUpdate is the semantic state an Agent reports through
// ToolUpdateSession. A field left out keeps what was reported before. Steps
// given replace the whole list, and an empty list that is not nil clears it.
type SessionUpdate struct {
	Title  string `json:"title,omitempty" description:"A short title of the task, a few words"`
	Status string `json:"status,omitempty" description:"One short sentence on what you are doing now"`
	Steps  []Step `json:"steps,omitzero" description:"The whole list of steps, each with its state"`
}
