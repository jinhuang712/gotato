package window

import (
	"context"

	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/record"
)

// Backend is the Daemon as the window sees it. Every call goes over the
// Daemon's HTTP contract; the window holds no Session of its own.
type Backend interface {
	// Status says how the Daemon stands.
	Status(ctx context.Context) (contract.Status, error)
	// Catalog says what a new Run in a workspace would be built from.
	Catalog(ctx context.Context, workspace string) (contract.Catalog, error)
	// RefreshCatalog fetches the catalog of providers and models again.
	RefreshCatalog(ctx context.Context, workspace string) (contract.Catalog, error)
	// Provider says what a provider has: its models, and which are shown.
	Provider(ctx context.Context, id string) (contract.ProviderModels, error)
	// AddProvider names a provider in the person's models file.
	AddProvider(ctx context.Context, p contract.NewProvider) (contract.ProviderInfo, error)
	// SetKey writes a provider's key to the person's key file, and RemoveKey
	// removes it.
	SetKey(ctx context.Context, provider, value string) error
	RemoveKey(ctx context.Context, provider string) error
	// SignIn starts a sign-in to a provider, and SignInState says how the last
	// one stands.
	SignIn(ctx context.Context, provider string) (contract.SignIn, error)
	SignInState(ctx context.Context, provider string) (contract.SignIn, error)
	// ShowModel shows a model in the composer, or stops showing it.
	ShowModel(ctx context.Context, m contract.ShowModel) error
	// SetDefault makes a model the default of a new conversation.
	SetDefault(ctx context.Context, model string) error
	// SoftCeilings says past which size each model's conversations are
	// compacted, and SuggestSoftCeilings also which size would have served
	// the person better.
	SoftCeilings(ctx context.Context) (contract.SoftCeilings, error)
	SuggestSoftCeilings(ctx context.Context) (contract.SoftCeilings, error)
	// SetSoftCeiling states that size for a model.
	SetSoftCeiling(ctx context.Context, s contract.SetSoftCeiling) error
	// Sessions lists the conversations, most recently updated first.
	Sessions(ctx context.Context) ([]contract.SessionInfo, error)
	// Search finds the conversations whose title or text holds text.
	Search(ctx context.Context, q contract.SearchQuery) (contract.SearchResult, error)
	// NewSession creates a conversation.
	NewSession(ctx context.Context, s contract.NewSession) (contract.SessionInfo, error)
	// Rename gives a conversation the title the person chose.
	Rename(ctx context.Context, session, title string) error
	// SetSessionWorkspace makes a conversation work in another folder or named
	// Workspace, or in none, from its next Run on.
	SetSessionWorkspace(ctx context.Context, session string, w contract.SetSessionWorkspace) (contract.SessionInfo, error)
	// Fork makes a second conversation from a copy of the first one's history.
	Fork(ctx context.Context, session string, f contract.Fork) (contract.SessionInfo, error)
	// Delete removes a conversation.
	Delete(ctx context.Context, session string) error
	// Prompt starts a Run with a message.
	Prompt(ctx context.Context, session string, p contract.Prompt) error
	// Send queues a message for the Run in flight.
	Send(ctx context.Context, session string, m contract.Message) (contract.Sent, error)
	// Withdraw takes back a message that waits for the Run in flight.
	Withdraw(ctx context.Context, session, message string) (contract.Withdrawn, error)
	// Abort stops the Run in flight. Pause holds it and those of its sub-agents
	// at their next safe point, and Resume lets them go on.
	Abort(ctx context.Context, session string) error
	Pause(ctx context.Context, session string) error
	Resume(ctx context.Context, session string) error
	// Workspaces lists the named Workspaces, NewWorkspace makes one,
	// ChangeWorkspace changes the parts of one that the change gives, and
	// RemoveWorkspace ends one.
	Workspaces(ctx context.Context) (contract.WorkspaceList, error)
	NewWorkspace(ctx context.Context, w contract.NewWorkspace) (contract.WorkspaceInfo, error)
	ChangeWorkspace(ctx context.Context, id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error)
	RemoveWorkspace(ctx context.Context, id string) error
	// MCPServers lists the MCP servers with how each stands, ChangeMCPServer
	// turns one off or on, and CheckMCPServer connects one now.
	MCPServers(ctx context.Context) (contract.MCPServerList, error)
	ChangeMCPServer(ctx context.Context, name string, c contract.ChangeMCPServer) (contract.MCPServerInfo, error)
	CheckMCPServer(ctx context.Context, name string) (contract.MCPServerInfo, error)
	// Helpers lists the sub-agents a conversation started, and those they
	// started, with what each used.
	Helpers(ctx context.Context, session string) ([]contract.Helper, error)
	// SessionMCPServers lists the MCP servers as one conversation has them, and
	// SetSessionMCPServer turns one off or on for it alone.
	SessionMCPServers(ctx context.Context, session string) ([]contract.SessionMCPServer, error)
	SetSessionMCPServer(ctx context.Context, session string, set contract.SetSessionMCPServer) ([]contract.SessionMCPServer, error)
	// RulesEverywhere lists the rules of every place, and SetRuleEnabled turns
	// one on or off in its file.
	RulesEverywhere(ctx context.Context) (contract.AtomicRuleList, error)
	SetRuleEnabled(ctx context.Context, slug string, change contract.SetRuleEnabled) (contract.AtomicRuleInfo, error)
	// Experimental says which experimental features are on, and
	// SetExperimental turns one on or off.
	Experimental(ctx context.Context) (contract.ExperimentalState, error)
	SetExperimental(ctx context.Context, change contract.SetExperimental) (contract.ExperimentalState, error)
	// RuleProposals lists the changes of rules the Agent suggested that stand
	// at a status, ApproveRuleProposal writes one to its rule's file, and
	// DismissRuleProposal puts one away.
	RuleProposals(ctx context.Context, status string) (contract.RuleProposalList, error)
	ApproveRuleProposal(ctx context.Context, id string, edits contract.ApproveProposal) (contract.ApprovedProposal, error)
	DismissRuleProposal(ctx context.Context, id string) (contract.RuleProposal, error)
	// Context reports the request the conversation would send next.
	Context(ctx context.Context, session string) (record.Report, error)
	// Compact compacts a conversation's history now.
	Compact(ctx context.Context, session string) error
	// Tasks lists the background tasks, newest first.
	Tasks(ctx context.Context) ([]contract.TaskInfo, error)
	// StopTask stops a background task.
	StopTask(ctx context.Context, id string) error
	// TaskOutput reads what a background task wrote, from a byte on or, with a
	// negative from, from as far back from its end.
	TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error)
	// Watch follows a conversation until ctx ends: it calls Apply for every
	// Event in order from the start of the Record, CaughtUp once the Events
	// the Record held as it connected were all applied, Reset when the Record
	// was replaced and the Events start over, and Link each time the
	// connection drops or comes back.
	Watch(ctx context.Context, session string, w Watcher) error
	// Notices calls open once the Daemon tells its notices, and then fn for
	// each of them, until ctx ends or the connection drops. What changes after
	// open was called is told, so what is read from then on does not go stale
	// unnoticed.
	Notices(ctx context.Context, open func(), fn func(contract.Notice)) error
}

// Watcher is what Watch calls. Each function runs on the goroutine that
// reads the Daemon.
type Watcher struct {
	Apply    func(e core.Event)
	CaughtUp func()
	Reset    func()
	Link     func(up bool)
}
