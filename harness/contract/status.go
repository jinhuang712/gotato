package contract

import "time"

// The directories a Daemon keeps its files in.
const (
	// DataSessionsDir is the directory of Status.DataDir that holds the Sessions.
	DataSessionsDir = "sessions"
	// DataLogsDir is the directory of Status.DataDir that holds the Daemon's log.
	DataLogsDir = "logs"
	// HomeGlobalDir is where Status.GlobalDir is under a home directory, with a
	// slash between its parts.
	HomeGlobalDir = ".config/gotato"
)

// Status is what the Daemon says about itself.
type Status struct {
	PID       int       `json:"pid"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
	Socket    string    `json:"socket"`
	// DataDir holds what the Daemon writes, and GlobalDir the person's
	// configuration.
	DataDir   string `json:"data_dir"`
	GlobalDir string `json:"global_dir"`
	Draining  bool   `json:"draining"`
	Leases    Leases `json:"leases"`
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
	// NoticeSchedules says the list of active schedules changed.
	NoticeSchedules = "schedules"
	// NoticeRules says one or more atomic rules changed through the Daemon.
	NoticeRules = "rules"
	// NoticeRuleProposals says a rule proposal was queued, approved, or
	// dismissed.
	NoticeRuleProposals = "rule-proposals"
	// NoticeExperimental says an experimental feature flag changed through the
	// Daemon.
	NoticeExperimental = "experimental"
)

// Notice is one event of RouteEvents: its Kind is the event's name.
type Notice struct {
	Kind string `json:"kind"`
}
