package contract

import "time"

// The routes the Daemon serves beside the runtime's HTTP contract. A Run
// started through the runtime's own routes lives as long as its request, so
// these routes start a Run on the Daemon's side and answer at once.
const (
	// RouteStatus answers GET with a Status.
	RouteStatus = "/daemon/v1/status"
	// RouteEvents answers GET with a server-sent-event stream of Notices. The
	// open connection is the Client's lease on the Daemon.
	RouteEvents = "/daemon/v1/events"
	// RouteCatalog answers GET with a Catalog; the query "workspace" names the
	// directory whose rules and skills it lists.
	RouteCatalog = "/daemon/v1/catalog"
	// RouteRefreshCatalog answers POST by fetching the catalog of providers
	// and models again, and then answers as RouteCatalog does.
	RouteRefreshCatalog = "/daemon/v1/catalog/refresh"
	// RouteSessions answers GET with a SessionList and POST (NewSession) with
	// the SessionInfo of the Session it created.
	RouteSessions = "/daemon/v1/sessions"
	// RouteSession answers GET with the SessionInfo of one Session, or 404.
	RouteSession = "/daemon/v1/sessions/{id}"
	// RouteSearch answers GET with a SearchResult of the text the query "q"
	// gives.
	RouteSearch = "/daemon/v1/search"
	// RoutePrompt answers POST (Prompt) with 202 once the Run is admitted. The
	// pattern's {id} is the Session.
	RoutePrompt = "/daemon/v1/sessions/{id}/prompt"
	// RouteMessages answers POST (Message) with a Sent.
	RouteMessages = "/daemon/v1/sessions/{id}/messages"
	// RouteMessage answers DELETE with a Withdrawn once the Steer or FollowUp
	// {message} that waits for the Run of the Session {id} is taken back, and
	// 409 invalid_state when it does not wait any more. An Interrupt cannot be
	// taken back.
	RouteMessage = "/daemon/v1/sessions/{id}/messages/{message}"
	// RoutePause answers POST, which has no body, with 204 once the pause of the
	// Run of the Session {id} is accepted: a person's pause, which holds the
	// helpers the Run depends on too. Work in flight can finish first, and
	// SessionInfo.Pause says how far the pause is.
	RoutePause = "/daemon/v1/sessions/{id}/pause"
	// RouteResume answers POST, which has no body, with 204 once the pause
	// RoutePause made is lifted, and no other. The same Run goes on: there is no
	// new prompt or Run, and nothing is rewound.
	RouteResume = "/daemon/v1/sessions/{id}/resume"
	// RouteTitle answers POST (Rename) with 204 once the title the person
	// gave is kept. The Agent's later reports do not replace it.
	RouteTitle = "/daemon/v1/sessions/{id}/title"
	// RouteFork answers POST (Fork) with the SessionInfo of a new Session that
	// holds a copy of this one's history. Either can then be deleted.
	RouteFork = "/daemon/v1/sessions/{id}/fork"
	// RouteHelpers answers GET with a HelperList: the helpers the Session {id}
	// spawned, with what each used.
	RouteHelpers = "/daemon/v1/sessions/{id}/helpers"
	// RouteTasks answers GET with a TaskList.
	RouteTasks = "/daemon/v1/tasks"
	// RouteStopTask answers POST by stopping the background task {id}.
	RouteStopTask = "/daemon/v1/tasks/{id}/stop"
	// RouteTaskOutput answers GET with a TaskOutput: what the background task
	// {id} wrote. The query "from" is a byte offset, which counts back from
	// the end when it is negative, and "max" the most bytes to answer, at
	// least 4. With neither, the answer starts at the start and holds
	// MaxTaskOutput bytes, which a larger max does not raise. It answers 404
	// not_found for a task that does not exist, 410 CodeOutputGone and 501
	// CodeOutputUnavailable.
	RouteTaskOutput = "/daemon/v1/tasks/{id}/output"
	// RouteShutdown answers POST by draining the Daemon and ending it.
	RouteShutdown = "/daemon/v1/shutdown"
	// RouteProviders answers POST (NewProvider) with the ProviderInfo of the
	// provider it named in ModelsFile.
	RouteProviders = "/daemon/v1/providers"
	// RouteProvider answers GET with the ProviderModels of the provider {id}.
	RouteProvider = "/daemon/v1/providers/{id}"
	// RouteProviderKey answers POST (SetKey) with 204 once the key of the
	// provider {id} is written to KeyFile, and DELETE with 204 once it is
	// removed from it. No route ever answers with a key.
	RouteProviderKey = "/daemon/v1/providers/{id}/key"
	// RouteProviderSignIn answers POST with the SignIn of a new sign-in to
	// the provider {id}, which only ProviderChatGPT has: its URL, which the
	// person opens, and SignInPending. The Daemon finishes the sign-in in
	// the background, bounded by a timeout, and sends NoticeCatalog once the
	// provider is connected. GET answers the SignIn of the last sign-in, and
	// 404 when there was none.
	RouteProviderSignIn = "/daemon/v1/providers/{id}/sign-in"
	// RouteShowModel answers POST (ShowModel) with 204 once the model is
	// shown in the composer, or no longer is.
	RouteShowModel = "/daemon/v1/models/shown"
	// RouteDefaultModel answers POST (SetDefault) with 204 once the model is
	// the default of a new conversation.
	RouteDefaultModel = "/daemon/v1/models/default"
	// RouteSoftCeilings answers GET with the SoftCeilings of the models
	// offered; with the query "suggest=true" it also works out which would
	// have served the person better, from their stored Sessions. It answers POST
	// (SetSoftCeiling) with 204 once the size is written to ModelsFile.
	RouteSoftCeilings = "/daemon/v1/models/soft-ceilings"
	// RouteScenarios answers GET with the ScenarioList, and POST
	// (NamedScenario) with 204 once the scenario is written to ModelsFile.
	RouteScenarios = "/daemon/v1/scenarios"
	// RouteWorkspaces answers GET with a WorkspaceList of the named
	// Workspaces, problems included, and POST (NewWorkspace) with the
	// WorkspaceInfo of the one it made. A Daemon with no configuration
	// directory has none, and refuses POST.
	RouteWorkspaces = "/daemon/v1/workspaces"
	// RouteWorkspace answers POST (ChangeWorkspace) with the WorkspaceInfo of
	// the Workspace {id} once it is changed, and DELETE with 204 once it is
	// removed: its directory is then a plain folder, and its Sessions go on.
	RouteWorkspace = "/daemon/v1/workspaces/{id}"
)

// The routes of the runtime's HTTP contract that the Daemon serves, because
// a Client calls them. Every other route of the runtime's handler answers 404
// through the Daemon.
const (
	// RuntimeRouteHealth answers GET with {"ok": true} while the Daemon runs.
	RuntimeRouteHealth = "/healthz"
	// RuntimeRouteReady answers GET with 200 when ready and 503 while draining.
	RuntimeRouteReady = "/readyz"
	// RuntimeRouteSession answers DELETE by deleting the Session {id} and its
	// Record.
	RuntimeRouteSession = "/v1/sessions/{id}"
	// RuntimeRouteAbort answers POST by stopping the Run of the Session {id}.
	RuntimeRouteAbort = "/v1/sessions/{id}/abort"
	// RuntimeRouteCompact answers POST by compacting the history of the
	// Session {id} now.
	RuntimeRouteCompact = "/v1/sessions/{id}/compact"
	// RuntimeRouteContext answers GET with the Report of what the model would
	// receive on the next Turn of the Session {id}.
	RuntimeRouteContext = "/v1/sessions/{id}/context"
	// RuntimeRouteStream answers GET with the server-sent stream of the
	// Events of the Session {id}.
	RuntimeRouteStream = "/v1/sessions/{id}/stream"
)

// The kinds of a Notice on RouteEvents.
const (
	// NoticeSessions says the list of Sessions, or a title, a running mark or
	// a pause in it, changed.
	NoticeSessions = "sessions"
	// NoticeTasks says a background task started or ended.
	NoticeTasks = "tasks"
	// NoticeCatalog says the configuration a new Run would use changed.
	NoticeCatalog = "catalog"
	// NoticeWorkspaces says the list of named Workspaces, or one of them,
	// changed through the Daemon.
	NoticeWorkspaces = "workspaces"
	// NoticeMCPServers says MCPFile was changed through the Daemon, or was found
	// changed as a Run was admitted or a server was checked, or that a server
	// connected, failed, listed other tools or stopped while idle.
	NoticeMCPServers = "mcp-servers"
)

// WhyMoved is the why of the reconnect frame that ends a Session's stream
// because the Session started or ended a Run in another Daemon. The Daemon
// that ended the stream knows where it goes on, so a Client opens it there
// again at once, after the last Event it has.
const WhyMoved = "moved"

// CodeNoKey is the code of the error a Prompt gets when no provider has a
// key.
const CodeNoKey = "no_api_key"

const (
	// CodeOutputGone is the code of the error for the output of a task whose
	// log was removed.
	CodeOutputGone = "output_gone"
	// CodeOutputUnavailable is the code of the error for the output of a task
	// whose execution backend does not give it.
	CodeOutputUnavailable = "output_unavailable"
)

// MaxTaskOutput is the most bytes of a task's output one TaskOutput covers.
const MaxTaskOutput = 256 << 10

// Status is what the Daemon says about itself.
type Status struct {
	PID       int       `json:"pid"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
	Socket    string    `json:"socket"`
	DataDir   string    `json:"data_dir"`
	GlobalDir string    `json:"global_dir"`
	Draining  bool      `json:"draining"`
	Leases    Leases    `json:"leases"`
	// Running are the Sessions with a Run in flight in this Daemon.
	Running []RunningSession `json:"running,omitempty"`
	// Paused are the IDs of those of Running that a person paused with the helpers
	// they depend on, sorted. A helper of one that starts in another Daemon waits
	// too.
	Paused []string `json:"paused,omitempty"`
	// Extensions are the optional parts this Daemon was built with, such as
	// ExtensionMCP. A Daemon with none answers an empty list.
	Extensions []string `json:"extensions"`
}

// RunningSession is a Session with a Run in flight.
type RunningSession struct {
	ID string `json:"id"`
	// Title is the title the list shows: one given or reported during the Run
	// is stored as the Run ends.
	Title string `json:"title,omitempty"`
	// Pause is SessionInfo.Pause of the Session.
	Pause string `json:"pause,omitempty"`
}

// Leases counts what keeps the Daemon alive. It ends once all are 0 for a
// while.
type Leases struct {
	Clients   int `json:"clients"`
	Runs      int `json:"runs"`
	Tasks     int `json:"tasks"`
	Schedules int `json:"schedules,omitempty"`
}

// The states of SessionInfo.Pause.
const (
	// PausePausing is a Run that is asked to pause while work in flight
	// finishes.
	PausePausing = "pausing"
	// PausePaused is a Run that does nothing until it is resumed.
	PausePaused = "paused"
)

// SessionInfo is one Session in the list.
type SessionInfo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Workspace   string `json:"workspace"`
	Parent      string `json:"parent,omitempty"`
	SpawnMode   string `json:"spawn_mode,omitempty"`
	CollabGroup string `json:"collab_group,omitempty"`
	NoSubagents bool   `json:"no_subagents,omitempty"`
	// MCPOff names the MCP servers that are off for this Session alone.
	MCPOff    []string  `json:"mcp_off,omitempty"`
	Model     string    `json:"model,omitempty"`
	Effort    string    `json:"effort,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Messages  int       `json:"messages"`
	Running   bool      `json:"running"`
	// Pause is PausePausing or PausePaused while the Run is held, and empty
	// otherwise. Running stays true, since the Run has not ended. It tells of the
	// Runs of this Daemon and of the others on the same desk; one on a remote
	// Instance, reached by HTTP forwarding, shows as Running alone.
	Pause string `json:"pause,omitempty"`
	// Helpers counts the background helpers this Session started whose report
	// has not reached it yet.
	Helpers int `json:"helpers,omitempty"`
	// Last is how the last Run ended. It is nil before one has and while one
	// goes.
	Last *LastRun `json:"last,omitempty"`
	// Metadata holds caller-supplied key/value pairs attached to the Session.
	Metadata map[string]string `json:"metadata,omitempty"`
}

// IsHelper reports whether the Session is an inline or background helper
// hidden from top-level conversation lists.
func (s SessionInfo) IsHelper() bool {
	return s.SpawnMode == SpawnModeWait || s.SpawnMode == SpawnModeNotify
}

// HelperList is the answer of GET RouteHelpers, the oldest first: the helpers
// a Session spawned (IsHelper) and those they spawned. A detached Session is a
// conversation of its own and is not among them.
type HelperList struct {
	Helpers []Helper `json:"helpers"`
}

// Helper is one helper and what it has used, so far while it runs.
type Helper struct {
	SessionInfo
	// Usage is by model, since a helper can run on another model than its
	// caller. It holds the requests of compactions too.
	Usage []ModelUsage `json:"usage,omitempty"`
}

// ModelUsage is what the requests to one model used together.
type ModelUsage struct {
	Model            string `json:"model"`
	Requests         int    `json:"requests"`
	InputTokens      uint64 `json:"input_tokens"`
	OutputTokens     uint64 `json:"output_tokens"`
	CacheReadTokens  uint64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens uint64 `json:"cache_write_tokens,omitempty"`
	// Cost is in US dollars at the prices of the Catalog, each request at the
	// tier of its own size. Priced is false when the model has no known price.
	Cost   float64 `json:"cost,omitempty"`
	Priced bool    `json:"priced,omitempty"`
}

// LastRun is how one Run ended, and what it answered.
type LastRun struct {
	// Status is the one run_ended gives: completed, canceled,
	// deadline_exceeded or failed.
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	// Reply is the start of the last text the model wrote in the Run, as it
	// wrote it, in Markdown.
	Reply string `json:"reply,omitempty"`
	// Error is the code of what failed, and CauseInterrupted for a Run that its
	// Daemon left unfinished.
	Error string `json:"error,omitempty"`
}

// SessionList is the answer of GET RouteSessions, most recently updated first.
type SessionList struct {
	Sessions []SessionInfo `json:"sessions"`
	// Next is the opaque cursor for the next page, or empty after the last page.
	Next string `json:"next,omitempty"`
}

// NewSession is the body of POST RouteSessions.
type NewSession struct {
	// ID names the Session explicitly when non-empty. Empty generates one.
	ID string `json:"id,omitempty"`
	// Workspace is the workspace the Session works in: a folder or named
	// Workspace on a desk, a logical identifier on a server, or empty.
	Workspace string `json:"workspace,omitempty"`
	// Parent is the Session this one was spawned by, if any.
	Parent string `json:"parent,omitempty"`
	// Model is the initial model, named as in Prompt. Empty uses the Catalog's default.
	Model string `json:"model,omitempty"`
	// Effort is the initial reasoning effort. Empty uses a default the model takes.
	Effort string `json:"effort,omitempty"`
	// NoSubagents disables the spawn, send, peek and control tools for this Session.
	NoSubagents bool `json:"no_subagents,omitempty"`
	// Metadata holds caller-supplied key/value pairs attached to the Session
	// on creation. Reserved runtime and harness keys are refused.
	Metadata map[string]string `json:"metadata,omitempty"`
}

// Prompt is the body of POST RoutePrompt. An empty Model or Effort keeps what
// the Session used last, or the Catalog's default for a new Session. Model
// is "<provider>/<model>"; one with no provider is the model of the first
// connected provider that has it.
type Prompt struct {
	// RequestID identifies this submission in run_started on the shared Session
	// stream. It does not deduplicate repeated submissions.
	RequestID string `json:"request_id,omitempty"`
	Text      string `json:"text"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// Before is the ID of an earlier message that started a Run. The Session
	// goes back to where it stood before that message, and Text is sent in its
	// place. What came after it stays in the Record, and the files stay as
	// they are. It is refused while a Run goes.
	Before string `json:"before,omitempty"`
	// After is such a message too, set in place of Before: the Session first
	// goes back to where it stood once the Run that message started had ended,
	// so the prompt goes on from the end of a part that was left behind.
	After string `json:"after,omitempty"`
	// Attachments are the files Text names.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// The kinds of a Message, as the runtime names them.
const (
	// MessageSteer is taken at the next Turn.
	MessageSteer = "steer"
	// MessageFollowUp is taken where the Run would settle.
	MessageFollowUp = "follow_up"
	// MessageInterrupt cuts the model call under way and is taken at once.
	MessageInterrupt = "interrupt"
)

// Fork is the body of POST RouteFork.
type Fork struct {
	// Before is the ID of a message that started a Run: the new Session holds
	// the history from before it. The Session that is forked stays as it is, and
	// its Run in flight goes on. Mutually exclusive with At.
	Before string `json:"before,omitempty"`
	// At is the Entry number (Event.Head().Number) of the Session's log to fork
	// at, inclusive: the new Session keeps Entries 1..At and settles an open
	// Run as interrupted when At lands in the middle of one. Mutually exclusive
	// with Before. Zero with empty Before copies the whole history, which is
	// refused while a Run goes.
	At uint64 `json:"at,omitempty"`
	// Workspace overrides the forked Session's working directory when non-empty.
	// Empty keeps the original Session's workspace unless DetachWorkspace is true.
	Workspace string `json:"workspace,omitempty"`
	// DetachWorkspace starts the forked Session unbound (no folder or named
	// Workspace) rather than inheriting the parent Session's workspace.
	DetachWorkspace bool `json:"detach_workspace,omitempty"`
	// Title sets a person-authored title for the forked Session when non-empty.
	// Empty appends " (fork)" to the original Session's title.
	Title string `json:"title,omitempty"`
	// NoSubagents disables the spawn, send, peek and control tools for the forked Session.
	NoSubagents bool `json:"no_subagents,omitempty"`
}

// Rename is the body of POST RouteTitle.
type Rename struct {
	Title string `json:"title"`
}

// SessionTitleBy is the key of a Session's metadata that says who set its
// title: TitleByPerson for a title the person gave, which the Agent's
// reports then leave as it is.
const SessionTitleBy = "title_by"

// TitleByPerson is the SessionTitleBy of a title the person gave.
const TitleByPerson = "person"

// Message is the body of POST RouteMessages.
type Message struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Attachments are the files Text names.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Sent is the answer of POST RouteMessages.
type Sent struct {
	// MessageID names the queued message in the Session's stream.
	MessageID string `json:"message_id,omitempty"`
	// Queued is true when a Run in flight took the message into its queue,
	// and false when the message started a Run of its own.
	Queued bool `json:"queued"`
	// Text is a queued message as the model will read it, with the lines of
	// its files.
	Text string `json:"text,omitempty"`
}

// Withdrawn is the answer of DELETE RouteMessage.
type Withdrawn struct {
	// Text is the message as the model would have read it, with the lines of
	// its files.
	Text string `json:"text"`
}

// Catalog is what a new Run would be built from.
type Catalog struct {
	// KeySet reports whether a provider is connected. Without one a Prompt
	// is refused with CodeNoKey.
	KeySet bool `json:"key_set"`
	// Providers are every provider a model can be reached through, by ID.
	Providers []ProviderInfo `json:"providers"`
	// Models are the models offered, grouped by provider.
	Models        []ModelInfo `json:"models"`
	DefaultModel  string      `json:"default_model"`
	DefaultEffort string      `json:"default_effort,omitempty"`
	Workspace     string      `json:"workspace,omitempty"`
	Rules         []RuleInfo  `json:"rules,omitempty"`
	Skills        []SkillInfo `json:"skills,omitempty"`
	Problems      []string    `json:"problems,omitempty"`
}

// ProviderInfo is one provider of models.
type ProviderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Connected is true when its key is set, in the environment or in
	// KeyFile.
	Connected bool `json:"connected"`
	// KeyVariable is the variable to set its key in.
	KeyVariable string `json:"key_variable,omitempty"`
	// Added is true when the person names it in ModelsFile: one they added
	// from the catalog, or one of their own.
	Added bool `json:"added,omitempty"`
}

// ProviderModels is the answer of GET RouteProvider: the provider, every
// model it has, newest first, and the default model.
type ProviderModels struct {
	Provider     ProviderInfo `json:"provider"`
	Models       []ShownModel `json:"models"`
	DefaultModel string       `json:"default_model"`
}

// ShownModel is one model of a provider, and whether the composer offers
// it.
type ShownModel struct {
	ModelInfo
	Shown bool `json:"shown"`
}

// NewProvider is the body of POST RouteProviders. With ID alone it adds the
// catalog's provider of that ID. With Name, Wire, Endpoint and KeyVariable
// it adds a provider of the person's own, whose ID is made from its name.
type NewProvider struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Wire        string `json:"wire,omitempty"`
	Endpoint    string `json:"endpoint,omitempty"`
	KeyVariable string `json:"key_variable,omitempty"`
	// Models are the names of the provider's models, as it knows them.
	Models []string `json:"models,omitempty"`
}

// SetKey is the body of POST RouteProviderKey.
type SetKey struct {
	Value string `json:"value"`
}

// ProviderChatGPT is the provider that runs models on the person's ChatGPT
// plan once they sign in with ChatGPT (RouteProviderSignIn).
const ProviderChatGPT = "chatgpt"

// The states of a SignIn.
const (
	// SignInPending is a sign-in that waits for the person's browser.
	SignInPending = "pending"
	// SignInConnected is a sign-in that connected the provider.
	SignInConnected = "connected"
	// SignInFailed is a sign-in that ended without connecting it; its
	// Message says why.
	SignInFailed = "failed"
)

// SignIn is the answer of RouteProviderSignIn: a sign-in to a provider.
type SignIn struct {
	// URL is where the person signs in, in their browser. It holds no
	// token.
	URL string `json:"url,omitempty"`
	// State is one of SignInPending, SignInConnected and SignInFailed.
	State string `json:"state"`
	// Message says why a sign-in failed.
	Message string `json:"message,omitempty"`
}

// ShowModel is the body of POST RouteShowModel. Model is
// "<provider>/<model>".
type ShowModel struct {
	Model string `json:"model"`
	Shown bool   `json:"shown"`
}

// SetDefault is the body of POST RouteDefaultModel. Model is
// "<provider>/<model>"; the effort stays when the model takes it.
type SetDefault struct {
	Model string `json:"model"`
}

// SoftCeilings is the answer of GET RouteSoftCeilings.
type SoftCeilings struct {
	Models []SoftCeiling `json:"models"`
	// Compactions is how many compactions of the stored Sessions say what a
	// compaction costs, and NeedsCompactions the fewest a suggestion rests on.
	// Both are 0 when no suggestion was asked for.
	Compactions      int `json:"compactions,omitempty"`
	NeedsCompactions int `json:"needs_compactions,omitempty"`
}

// SoftCeiling is the size past which the conversations of a model are
// compacted when a Run ends.
type SoftCeiling struct {
	// Model is "<provider>/<model>".
	Model string `json:"model"`
	// Tokens is the size in force. Zero is none: a conversation is compacted
	// only when the model's window is nearly full.
	Tokens int `json:"tokens"`
	// Stated is true when the person states the size in ModelsFile.
	Stated bool `json:"stated,omitempty"`
	// Suggested is a size that would have served the person better. Nil is
	// none, or one that is not sure enough; a size the person states gets none.
	Suggested *SuggestedCeiling `json:"suggested,omitempty"`
}

// SuggestedCeiling is a soft ceiling worked out from the person's own work on
// the model, the best balance of what that work would have cost and how often it
// would have been compacted. Each share is of what the work comes to at the size
// in force, and a negative one is a change the other way.
type SuggestedCeiling struct {
	Tokens int `json:"tokens"`
	// CostLess is how much less the work would have cost, 0.06 for 6%.
	CostLess float64 `json:"cost_less"`
	// TimeMore is how much longer the Agent would have worked, since it reads
	// files again after each compaction, and CompactionsMore how many more
	// compactions there would have been.
	TimeMore        float64 `json:"time_more"`
	CompactionsMore float64 `json:"compactions_more"`
}

// SetSoftCeiling is the body of POST RouteSoftCeilings. Model is
// "<provider>/<model>". Tokens of 0 takes the person's size out of ModelsFile,
// and a negative one turns the soft ceiling off.
type SetSoftCeiling struct {
	Model  string `json:"model"`
	Tokens int    `json:"tokens"`
}

// ModelInfo is one model a Run can use.
type ModelInfo struct {
	// ID is "<provider>/<model>".
	ID string `json:"id"`
	// Name is the name the person reads. Empty is the ID.
	Name string `json:"name,omitempty"`
	// Provider is the name of the model's provider.
	Provider string `json:"provider,omitempty"`
	// WindowTokens is the size of the model's context window. Zero is not
	// known.
	WindowTokens int `json:"window_tokens"`
	// Efforts are the efforts the model takes, least first. None is a model
	// that takes no effort.
	Efforts []string `json:"efforts,omitempty"`
	// Rates are the model's prices. Nil is not known, and then no cost is
	// shown for it.
	Rates *Rates `json:"rates,omitempty"`
	// CacheMinutes is how long the model's provider keeps the prompt cache a
	// request writes or reads. Zero is not known.
	CacheMinutes int `json:"cache_minutes,omitempty"`
}

// The files in the configuration directory the person states their models
// in. Each is read again every time it is needed.
const (
	// KeyFile holds lines of NAME=value: the keys of the providers.
	KeyFile = "env"
	// ModelsFile holds the default model, the models offered, and the
	// providers the catalog lacks or that differ from it.
	ModelsFile = "models.json"
	// WebFile names the search services of ToolWebSearch, in the order they
	// are asked.
	WebFile = "web.json"
)

// Rates are the prices of a model, in US dollars per million tokens: input
// sent fresh, input read from the prompt cache, input written to it, and
// output. A request whose prompt is larger than a tier's AboveTokens is
// priced at that tier's rates.
type Rates struct {
	Input      float64    `json:"input"`
	CacheRead  float64    `json:"cache_read"`
	CacheWrite float64    `json:"cache_write"`
	Output     float64    `json:"output"`
	Tiers      []RateTier `json:"tiers,omitempty"`
}

// At is the rates of a request whose prompt holds prompt tokens: those of the
// largest tier the prompt is larger than, else the base rates.
func (r Rates) At(prompt uint64) Rates {
	out, above := r, 0
	for _, t := range r.Tiers {
		if prompt > uint64(max(t.AboveTokens, 0)) && t.AboveTokens >= above {
			above = t.AboveTokens
			out = Rates{Input: t.Input, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Output: t.Output}
		}
	}
	return out
}

// RateTier is the prices of a request whose prompt is larger than
// AboveTokens.
type RateTier struct {
	AboveTokens int     `json:"above_tokens"`
	Input       float64 `json:"input"`
	CacheRead   float64 `json:"cache_read"`
	CacheWrite  float64 `json:"cache_write"`
	Output      float64 `json:"output"`
}

// RuleInfo is one rule file of the configuration.
type RuleInfo struct {
	Layer string `json:"layer"`
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// SkillInfo is one skill of the configuration.
type SkillInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Layer       string `json:"layer"`
	Path        string `json:"path"`
	Bytes       int    `json:"bytes"`
}

// TaskInfo is one background task.
type TaskInfo struct {
	ID        string    `json:"id"`
	Session   string    `json:"session"`
	Command   string    `json:"command"`
	PID       int       `json:"pid"`
	Log       string    `json:"log"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	Running   bool      `json:"running"`
	ExitCode  int       `json:"exit_code"`
}

// TaskList is the answer of GET RouteTasks, newest first.
type TaskList struct {
	Tasks []TaskInfo `json:"tasks"`
}

// TaskOutput is a piece of what a background task wrote. It never splits a
// rune, and a byte that is not UTF-8 is U+FFFD in Text.
type TaskOutput struct {
	Text string `json:"text"`
	// From and Next are the range of bytes that Text stands for. The output
	// goes on at Next.
	From int64 `json:"from"`
	Next int64 `json:"next"`
	// Size is how many bytes the task wrote so far.
	Size int64 `json:"size"`
	// Running is true until the task ends, and ExitCode is its exit code then.
	// The output of a task that ended is whole.
	Running  bool `json:"running"`
	ExitCode int  `json:"exit_code"`
}

// Notice is one event of RouteEvents: its Kind is the event's name.
type Notice struct {
	Kind string `json:"kind"`
}
