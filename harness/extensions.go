package harness

import (
	"context"
	"net/http"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/models"
)

// This file is what a program gives a Harness to work with, by its Config. The
// Harness calls each from many goroutines at once.

// Models is where the Harness finds the models a Run can use and changes
// the person's choices of them. Each call reads them as they stand.
type Models interface {
	// Catalog is the providers, the models offered, the default and the
	// problems of the person's choices; KeySet reports whether a provider
	// is connected.
	Catalog() contract.Catalog
	// Provider is the provider of an ID with every model it has, which of
	// them the composer offers, and the default model.
	Provider(id string) (contract.ProviderModels, bool)
	// Choose finds the model of an ID on a connected provider: its whole ID,
	// and the effort it is given, which is effort when it takes it and else
	// its own. The model is empty when no connected provider has it. The error
	// is the refusal of a Run while it is not known whether one has it, such as
	// before a broken file of the person's was ever read.
	Choose(id, effort string) (model, chosen string, err error)
	// Model is the model of a whole ID and an effort.
	Model(id, effort string) models.Model
	// SoftCeiling is the soft ceiling the person states for the model of an
	// ID, in tokens (compaction.CompactPolicy.SoftCeilingTokens): 0 states none,
	// and a negative one turns it off.
	SoftCeiling(id string) int
	// SetSoftCeiling states the soft ceiling of a model; 0 takes the person's
	// away.
	SetSoftCeiling(s contract.SetSoftCeiling) error
	// Scenarios are what the person states of the kinds of work a Session is
	// spawned for, by name.
	Scenarios() map[string]contract.Scenario
	// SetScenario puts a scenario in place of the person's of its name, and
	// takes that away when it states nothing.
	SetScenario(s contract.NamedScenario) error
	// Refresh fetches the catalog of providers again.
	Refresh(ctx context.Context) error
	// SetKey writes the key of the provider of an ID, and RemoveKey removes it.
	// Each is refused when another key would still count.
	SetKey(provider, value string) error
	RemoveKey(provider string) error
	// ShowModel shows a model in the composer, or stops showing it.
	ShowModel(m contract.ShowModel) error
	// SetDefault makes a model the default of a new conversation.
	SetDefault(model string) error
	// AddProvider adds the catalog's provider of p.ID, or one of the
	// person's own when p has a name, and returns it as the catalog route
	// lists it.
	AddProvider(p contract.NewProvider) (contract.ProviderInfo, error)
	// SignIn starts the sign-in of the provider of an ID and returns the URL
	// the person opens. It goes on in the background, bounded by ctx, and
	// finished is called once with its outcome: nil when the provider is
	// connected.
	SignIn(ctx context.Context, id string, finished func(error)) (string, error)
}

// Registry is what the person wrote for the Agent, as registry.Registry keeps
// it: one Snapshot for a workspace, which a Run holds from its start to its
// end.
type Registry interface {
	// Pin gives the Snapshot of a workspace to the next Run of a Session and to
	// the Runs that follow on it, until release. The Harness calls release
	// once.
	Pin(session models.SessionID, workspace string) (snap *registry.Snapshot, release func(), err error)
	// Held is the Snapshot the Run of a Session holds or, with none pinned,
	// that of its last Run. It is nil when none is known.
	Held(session models.SessionID) *registry.Snapshot
	// Current is the Snapshot a new Run in a workspace would hold.
	Current(workspace string) (*registry.Snapshot, error)
	// ContextBuilder puts the instruction of the Snapshot a Session holds in
	// front of its requests. Nil is the runtime's default.
	ContextBuilder() core.ContextBuilder
	// Forget drops what is kept of a Session that was deleted.
	Forget(session models.SessionID)
}

var _ Registry = (*registry.Registry)(nil)

// ToolProvider is an extension that gives every Agent the tools of external
// servers, such as MCP servers. The Harness knows none of its protocol: it
// pins the servers for a Run and tells the model of their tools. It is safe for
// concurrent use.
type ToolProvider interface {
	// Name is what contract.Status.Extensions calls the extension.
	Name() string
	// Pin reads the configuration once and keeps the servers that are on from
	// stopping or closing until the pin is released. It starts none. A nil
	// ToolPin means that none is on, and then there is nothing to release.
	// changed reports that the configuration is another than the Clients were
	// last told of.
	Pin() (pin ToolPin, changed bool)
	// Close closes every server. Whoever gave the provider to a Harness calls
	// it once that Harness is closed.
	Close() error
}

// ToolPin holds servers for a Run and for any follow-on Run under the same
// admission.
type ToolPin interface {
	// Names are the servers it holds, in a stable order.
	Names() []string
	// List starts a server when it is stopped and lists its tools. A server
	// that fails has none. Calls for different servers may run at once.
	List(ctx context.Context, name string) ToolServer
	// Release lets the servers go. The Harness calls it once.
	Release()
}

// MCPServers is what the routes ask of a ToolProvider whose servers are MCP
// servers, beside the port. A provider without it has its tools and nothing of
// MCP: no route, no server a Session can switch, and no NoticeMCPServers.
type MCPServers interface {
	// Servers is every server by name, with how each stands. It starts none
	// and tells no Client.
	Servers() []contract.MCPServerInfo
	// Processes is what the process of each running server uses, by name.
	Processes(ctx context.Context) map[string]contract.MCPProcess
	// Mount adds the routes that manage the servers. changed tells the
	// Clients: a route calls it once it changed the servers or found them
	// changed, and the provider once a server connected, failed, listed other
	// tools or stopped while idle.
	Mount(mux *http.ServeMux, changed func())
}

// TaskSource is where the background tasks of the Agents live.
type TaskSource interface {
	// Tasks lists every task, newest first.
	Tasks() []contract.TaskInfo
	// StopTask stops a task, or fails: with not_found when there is none of that
	// ID, and with invalid_state when it does not end, in words for the person.
	StopTask(id string) error
	// TaskOutput reads what a task wrote, as contract.RouteTaskOutput says, or
	// fails with not_found when there is none of that ID.
	TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error)
	// Running counts the tasks still running.
	Running() int
}

// AttachmentStore persists and describes files attached to messages.
type AttachmentStore interface {
	// Keep returns the reference that a message of the Session carries for
	// file, and keeps what it names for as long as folder (the Session's
	// attachment group, shared with forks) is in use. A file that came as Data
	// is persisted under folder. For one that came as a Path, where it lies
	// says who keeps it: a reference the store keeps under another folder is
	// copied to this one, since that folder goes with its own Sessions, and any
	// other is the person's own and is returned as it is.
	Keep(ctx context.Context, folder string, file contract.Attachment) (ref string, err error)
	// Describe validates ref and returns a short human-readable note for the
	// model (such as format and size).
	Describe(ctx context.Context, ref string) (note string, err error)
	// Sweep removes attachment folders no longer present in active, when
	// active is called. Adapters that manage blob lifecycle externally may
	// return nil without calling active.
	Sweep(ctx context.Context, active func() (map[string]bool, error)) error
}

// Workspaces is where the Harness finds the named Workspaces of the person
// and changes them. A Session in one works in its directory, which the
// registry and the sandbox read; this is the person's side of it.
type Workspaces interface {
	// List is every Workspace by name, with what could not be read of it.
	List() contract.WorkspaceList
	// Create makes a Workspace.
	Create(n contract.NewWorkspace) (contract.WorkspaceInfo, error)
	// Change changes the parts of the Workspace of an ID that c gives.
	Change(id string, c contract.ChangeWorkspace) (contract.WorkspaceInfo, error)
	// Remove ends the Workspace of an ID, and leaves its directory as a plain
	// folder.
	Remove(id string) error
}

// RulesService manages Gotato-specific atomic rule files across global and
// workspace layers.
type RulesService interface {
	List(workspace string) contract.AtomicRuleList
	// Everywhere lists the global rules, then those of every named Workspace
	// and of the folders it binds, then those of folders.
	Everywhere(folders []string) contract.AtomicRuleList
	Get(scope, workspace, slug string) (contract.AtomicRuleInfo, error)
	Save(req contract.SaveRule) (contract.AtomicRuleInfo, error)
	SetEnabled(slug string, req contract.SetRuleEnabled) (contract.AtomicRuleInfo, error)
	Delete(scope, workspace, slug string, expectedRevision *string) error
}

// ProposalService manages queued rule proposals generated by ToolRemember.
type ProposalService interface {
	List(status string) (contract.RuleProposalList, error)
	Enqueue(req proposals.EnqueueRequest) (contract.RuleProposal, bool, error)
	Approve(id string, overrides contract.ApproveProposal) (contract.ApprovedProposal, error)
	Dismiss(id string) (contract.RuleProposal, error)
}

// ExperimentalService reads and updates the Daemon's experimental feature flags.
type ExperimentalService interface {
	Get() contract.ExperimentalState
	Set(patch contract.SetExperimental) (contract.ExperimentalState, error)
	RememberEnabled() bool
}
