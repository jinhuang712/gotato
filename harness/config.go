package harness

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Config is what a Harness is built from.
type Config struct {
	// Store keeps the Sessions' Records and the Instances' Liveness rows.
	// When Store.Records is set, Harness uses Store directly instead of
	// opening a FileStore or MemoryStore from DataDir; Store.Liveness may be
	// a separate adapter, or nil when Store.Records also implements
	// store.Liveness.
	Store store.Store
	// DataDir holds the Sessions, in <DataDir>/sessions, when Store.Records
	// is nil. Empty keeps them in memory.
	DataDir string
	// GlobalDir is the person's configuration directory, reported in Status.
	GlobalDir string
	// Version is the Daemon's version, reported in Status.
	Version string
	// Address is the HTTP endpoint other Instances use to reach this Harness
	// (such as "http://10.0.0.7:8080"), advertised in Liveness.
	Address string
	// Forward configures HTTP forwarding to another live Instance's advertised
	// Address (from Liveness) when a request reaches an Instance that is not
	// currently writing the Session. Nil disables HTTP forwarding; local
	// Unix-socket peers (Peers) are unaffected.
	Forward *ForwardConfig
	// Bounds guards this Instance's in-memory Sessions and busy policy.
	// When Queue is empty, host.QueuePolicyWait is used.
	Bounds host.Bounds
	// Warm sets how long idle Sessions stay in memory and whether they
	// compact while idle. Zero uses the runtime's default.
	Warm host.WarmPolicy
	// Heartbeat configures how this Instance renews its Liveness row.
	// Zero uses the runtime's default.
	Heartbeat host.Heartbeat
	// DrainTimeout bounds how long Drain waits for Runs in flight.
	// Zero uses the runtime's default.
	DrainTimeout time.Duration
	// StreamPoll sets how often an idle Session stream polls the Store for
	// Events written by another Instance. Zero uses the runtime's default.
	// While Forward allows an address, it is also how often a stream asks
	// whether the writer of its Session moved: zero is once a second, and a
	// negative value is never.
	StreamPoll time.Duration
	// Admitter optionally gates every Harness-managed Run admission before
	// Harness transfers its pins (evaluated outside the Runner's internal table
	// lock). Nil allows all Runs.
	Admitter host.Admitter
	// Models are the models a Run can use and the person's choices of them.
	// Nil is none, and then NewModel builds every model.
	Models Models
	// NewModel builds the model of a model ID and an effort. Nil builds it
	// with Models.
	NewModel func(model, effort string) (models.Model, error)
	// Ready is called once with the Harness, before any Run, schedule or other
	// work of it starts, so that the functions of this Config can ask it. New
	// may still fail after it. Nil does nothing.
	Ready func(h *Harness)
	// Tools are the native tools of every Agent: every request declares them.
	Tools []models.Tool
	// InternalTools are Gotato's own tools beside the native ones. The model
	// runs them with call, from the definitions a notice gives it.
	InternalTools []models.Tool
	// ModelTools returns the tools an Agent on a model of facts has besides
	// Tools, such as one that shows it images. Nil is none.
	ModelTools func(facts models.ModelFacts) []models.Tool
	// Registry is what the person wrote for the Agent: the instructions, rules
	// and skills of each workspace. Nil is none.
	Registry Registry
	// Problems is what is wrong with the person's files beside those that
	// Models and Registry read, for a Catalog. Nil is nothing.
	Problems func() []contract.Problem
	// Attachments persists and describes files carried by messages. When nil,
	// Harness uses a local-disk store over FilesDir and DescribeFile.
	Attachments AttachmentStore
	// FilesDir holds the files that messages carried, in a folder for each
	// Session, when Attachments is nil. Empty refuses uploaded file bytes.
	FilesDir string
	// DescribeFile says in a few words what the file at a path is, such as its
	// format and size, when Attachments is nil. Nil calls each a file.
	DescribeFile func(path string) string
	// Tasks are the background tasks. Nil is none.
	Tasks TaskSource
	// Workspaces are the named Workspaces. Nil is none, and none can be made.
	Workspaces Workspaces
	// Rules manages Gotato-specific atomic rule files. Nil disables rule routes.
	Rules RulesService
	// Proposals manages queued rule proposals from ToolRemember. Nil disables remember proposals.
	Proposals ProposalService
	// Experimental manages optional experimental feature toggles. Nil treats all flags as disabled.
	Experimental ExperimentalService
	// ResolveWorkspace resolves and validates the workspace named when a
	// Session is created or forked. Nil accepts any workspace string as-is
	// (including empty or logical identifiers) without touching the local
	// filesystem.
	ResolveWorkspace func(asked string) (string, error)
	// NameWorkspace is the name of the workspace a stored Session has, for all
	// who ask, such as the real path of a folder that was opened through a link.
	// It gives a name of ResolveWorkspace back unchanged. Every read of a Session
	// asks it, so it asks no service and refuses nothing. Nil keeps what is
	// stored.
	NameWorkspace func(stored string) string
	// Search handles GET RouteSearch when set (for example, backed by a
	// database full-text index). Nil falls back to scanning the newest
	// Sessions in memory.
	Search func(ctx context.Context, q contract.SearchQuery) (contract.SearchResult, error)
	// ToolProvider gives every Agent the tools of external servers. That of MCP
	// servers, harness/cmd/mcp, brings the routes that manage them too. Nil is
	// none. Close leaves it open.
	ToolProvider ToolProvider
	// Forget is called once a Session is deleted, so that the services beside
	// Registry drop what they keep for it. Nil does nothing.
	Forget func(session models.SessionID)
	// SweepScratch removes orphan Scratchpads of deleted Sessions and stale
	// Scratchpads untouched longer than maxAge. Nil does nothing.
	SweepScratch func(existing func() (keep, active map[string]bool, err error), maxAge time.Duration) error
	// Socket is the Daemon's socket, reported in Status.
	Socket string
	// Instance is the Runner's Instance label prefix. Empty uses "harness".
	Instance string
	// Peers lists the sockets of the other Daemons that may serve the same
	// DataDir, such as the one an upgrade left at work. Nil is none.
	Peers func() []string
}

// withDefaults is c with a local store of files and a registry of nothing where
// it names none.
func (c Config) withDefaults() Config {
	if c.Attachments == nil {
		c.Attachments = newLocalAttachmentStore(c.FilesDir, c.DescribeFile)
	}
	if c.Registry == nil {
		c.Registry = noRegistry{}
	}
	return c
}

// sharesStore reports whether other remote Instances may use the store of c: it
// is given one, or it tells them its Address, or it forwards to them.
func (c Config) sharesStore() bool {
	return c.Store.Records != nil || c.Address != "" || c.Forward != nil
}

// openStore opens the store of the Sessions: the one c is given, or files under
// DataDir, or one in memory.
func (c Config) openStore() (store.Store, error) {
	if c.Store.Records != nil {
		liveness := c.Store.Liveness
		if liveness == nil {
			liveness, _ = c.Store.Records.(store.Liveness)
		}
		if liveness == nil {
			return store.Store{}, errors.New("harness: Store.Liveness is nil")
		}
		return store.Store{Records: c.Store.Records, Liveness: liveness}, nil
	}
	if c.DataDir == "" {
		mem := store.NewMemoryStore()
		return store.Store{Records: mem, Liveness: mem}, nil
	}
	files, err := store.NewFileStore(filepath.Join(c.DataDir, contract.DataSessionsDir))
	if err != nil {
		return store.Store{}, fmt.Errorf("harness: open the store: %w", err)
	}
	return store.Store{Records: files, Liveness: files}, nil
}
