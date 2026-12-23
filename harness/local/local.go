// Package local assembles the harness's services into the one a desk runs:
// the Shared Sandbox, the tools of the web, the Service Registry, the named
// Workspaces and the protocol tools behind one Harness, all in one process, with
// the extension the program gives it, such as the MCP servers. The Daemon and the
// headless command start here, so both run the same Agent with the same tools.
package local

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/experimental"
	"github.com/jinhuang712/gotato/harness/proposals"
	"github.com/jinhuang712/gotato/harness/protocol"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/rules"
	"github.com/jinhuang712/gotato/harness/sandbox"
	"github.com/jinhuang712/gotato/harness/web"
	"github.com/jinhuang712/gotato/harness/workspaces"
)

// scratchDir is the directory under the data directory that holds the
// Scratchpad of each Session.
const scratchDir = "scratch"

// filesDir is the directory that holds the files messages carried: under the
// data directory, or in the temporary scratch directory when there is none.
const filesDir = "attachments"

// defaultWorkspaceDir is the durable Gotato-owned workspace directory used by
// unbound Sessions (never swept like Scratchpads).
const defaultWorkspaceDir = "workspace"

// Config is what a local harness is built from.
type Config struct {
	// DataDir holds the Sessions and their Scratchpads. Empty keeps the
	// Sessions in memory and the Scratchpads in a temporary directory, which
	// Close removes.
	DataDir string
	// GlobalDir is the person's configuration directory: the Global layer of
	// rules and skills, and the key file and models file.
	GlobalDir string
	// Version is the Daemon's version.
	Version string
	// Socket is the Daemon's socket, reported in its Status.
	Socket string
	// Instance is the Runner's Instance label prefix. Empty uses "harness".
	Instance string
	// Peers lists the sockets of the other Daemons of the desk. Nil is none.
	Peers func() []string
	// NewModel builds the model of a model ID and an effort. Nil builds it
	// on its provider.
	NewModel func(model, effort string) (models.Model, error)
	// ChatGPT is where Sign in with ChatGPT and the plan's API are reached.
	// The zero value is OpenAI's.
	ChatGPT accounts.ChatGPTConfig
	// ToolProvider gives every Agent the tools of external servers. Nil is none.
	// New takes it over: Close closes it, and so does a New that fails.
	ToolProvider harness.ToolProvider
}

// Local is a Harness with the services it was assembled from.
type Local struct {
	*harness.Harness

	sandbox *sandbox.Sandbox
	reg     *registry.Registry
	// tools is the extension the harness was given; nil is none.
	tools harness.ToolProvider
	// temp is the scratch directory when it is a temporary one.
	temp string
}

// commandDir is the folder of the running program when it holds the gotato
// command, as the app does, so the Agent finds the command there. It is empty
// when it does not.
func commandDir() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(self)
	if _, err := os.Stat(filepath.Join(dir, "gotato")); err != nil {
		return ""
	}
	return dir
}

// New assembles the harness's services.
func New(cfg Config) (*Local, error) {
	l, err := assemble(cfg)
	if err != nil {
		return nil, errors.Join(err, closeTools(cfg.ToolProvider))
	}
	return l, nil
}

// assemble is New, and leaves the ToolProvider open when it fails.
func assemble(cfg Config) (*Local, error) {
	scratch, base, temp, err := scratchRoot(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	l := &Local{temp: temp, tools: cfg.ToolProvider}
	named := workspaces.New(workspaces.Config{GlobalDir: cfg.GlobalDir})
	defaultWS := filepath.Join(base, defaultWorkspaceDir)
	// The tools ask the Harness for a Session's workspace on every call, and
	// the Harness is built after them.
	l.sandbox, err = sandbox.New(sandbox.Config{
		ScratchDir:       scratch,
		DefaultWorkspace: defaultWS,
		Workspace:        func(session models.SessionID) (string, error) { return l.Workspace(session) },
		Folders:          foldersWith(named),
		CommandDir:       commandDir(),
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("local: start the sandbox: %w", err), l.removeTemp())
	}
	account := accounts.New(accounts.Config{Dir: cfg.GlobalDir, CatalogDir: cfg.DataDir, ChatGPT: cfg.ChatGPT})
	outside, err := web.New(web.Config{Dir: cfg.GlobalDir, Key: account.Key, Scratchpad: l.sandbox.MakeScratchpad})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("local: start the web tools: %w", err), l.sandbox.Close(), l.removeTemp())
	}
	reg := registry.New(registry.Config{GlobalDir: cfg.GlobalDir, Named: namedWith(named), DefaultWorkspace: defaultWS})
	l.reg = reg
	l.Harness, err = harness.New(l.harnessConfig(cfg, harnessDeps{
		temp: temp, named: named, account: account, outside: outside, reg: reg,
	}))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("local: start the harness: %w", err), l.sandbox.Close(), l.removeTemp())
	}
	return l, nil
}

type harnessDeps struct {
	temp    string
	named   *workspaces.Store
	account *accounts.Accounts
	outside *web.Web
	reg     *registry.Registry
}

func (l *Local) harnessConfig(cfg Config, d harnessDeps) harness.Config {
	rulesSvc, propsSvc, expSvc := newRuleServices(cfg, d)
	// update_session asks the Harness, built after it, who gave a Session's title.
	byPerson := func(session models.SessionID) bool { return l.TitleByPerson(session) }
	return harness.Config{
		DataDir: cfg.DataDir, GlobalDir: cfg.GlobalDir, Version: cfg.Version, Socket: cfg.Socket, Instance: cfg.Instance, Peers: cfg.Peers,
		Models:           d.account,
		NewModel:         cfg.NewModel,
		Tools:            l.sandbox.Tools(),
		InternalTools:    append(d.outside.Tools(), protocol.UpdateSession(byPerson)),
		SessionTools:     func(session models.SessionID) []models.Tool { return protocol.Skills(d.reg.Held(session)) },
		ContextBuilder:   l.contextBuilder(d.reg.ContextBuilder()),
		ModelTools:       l.modelTools,
		Pin:              pinWith(d.reg),
		Versions:         versionsWith(d.reg),
		MatchPathRules:   matchPathRulesWith(d.reg),
		Describe:         describeWith(d.reg, d.outside),
		FilesDir:         filepath.Join(cmp.Or(cfg.DataDir, d.temp), filesDir),
		DescribeFile:     sandbox.DescribeFile,
		Tasks:            taskSource{l.sandbox},
		Workspaces:       d.named,
		Rules:            rulesSvc,
		Proposals:        propsSvc,
		Experimental:     expSvc,
		ResolveWorkspace: localWorkspace,
		ToolProvider:     cfg.ToolProvider,
		Forget:           l.forget,
		SweepScratch:     l.sandbox.Sweep,
	}
}

func newRuleServices(cfg Config, d harnessDeps) (harness.RulesService, harness.ProposalService, harness.ExperimentalService) {
	ruleStore := rules.NewStore()
	expStore := experimental.New(cfg.GlobalDir)
	propStore := localProposals{Store: proposals.New(cfg.DataDir, cfg.GlobalDir, ruleStore), named: d.named}
	return &localRules{globalDir: cfg.GlobalDir, store: ruleStore, reg: d.reg, named: d.named}, propStore, expStore
}

// Close closes the Harness, then the ToolProvider whose servers it held, stops
// every background task, and removes a temporary scratch directory.
func (l *Local) Close(ctx context.Context) error {
	return errors.Join(l.Harness.Close(ctx), closeTools(l.tools), l.sandbox.Close(), l.removeTemp())
}

// closeTools closes a ToolProvider, if there is one.
func closeTools(tools harness.ToolProvider) error {
	if tools == nil {
		return nil
	}
	return tools.Close()
}

// localWorkspace resolves a desk workspace to a cleaned, absolute existing
// directory, or preserves "" for an unbound Session.
func localWorkspace(asked string) (string, error) {
	if asked == "" {
		return "", nil
	}
	workspace, err := filepath.Abs(asked)
	if err != nil {
		return "", models.ErrorOf(models.CodeInvalidArgument, "local: workspace "+asked+" is not a path")
	}
	stat, err := os.Stat(workspace)
	// [CONTRACT] a desk Session's tools work in a directory that exists.
	if err != nil || !stat.IsDir() {
		return "", models.ErrorOf(models.CodeInvalidArgument, "local: workspace "+workspace+" is not a directory")
	}
	return workspace, nil
}

// scratchRoot returns the scratch directory, the data root holding sibling
// scratch/workspace/attachments directories, and the temporary root to remove
// on Close (empty when DataDir is configured).
func scratchRoot(dataDir string) (scratch, base, temp string, err error) {
	if dataDir != "" {
		return filepath.Join(dataDir, scratchDir), dataDir, "", nil
	}
	// [DATA-LOSS] keep temporary scratch/ and workspace/ as siblings so scratchpad sweeping never deletes the unbound workspace.
	temp, err = os.MkdirTemp("", "gotato-scratch-")
	if err != nil {
		return "", "", "", fmt.Errorf("local: make a temporary data directory: %w", err)
	}
	return filepath.Join(temp, scratchDir), temp, temp, nil
}

// removeTemp removes the temporary scratch directory, if there is one.
func (l *Local) removeTemp() error {
	if l.temp == "" {
		return nil
	}
	return os.RemoveAll(l.temp)
}

// contextBuilder omits subagent tool descriptions from the static system
// instruction for Sessions created with subagents disabled.
func (l *Local) contextBuilder(base core.ContextBuilder) core.ContextBuilder {
	return core.ContextBuilderFunc(func(ctx context.Context, snapshot core.ContextSnapshot) (core.ModelContext, error) {
		built, err := base.Build(ctx, snapshot)
		if err != nil {
			return built, err
		}
		if l.Harness != nil && l.SubagentsDisabled(snapshot.SessionID) && built.SystemInstructions == registry.GlobalInstruction() {
			built.SystemInstructions = registry.GlobalInstructionWithoutSubagents()
		}
		return built, nil
	})
}

// modelTools gives every model the view tool: held to the largest image a
// model that takes images reads in full, and one that says what the file is
// and shows nothing to a model that takes none.
func (l *Local) modelTools(facts models.ModelFacts) []models.Tool {
	if !facts.Images {
		return []models.Tool{l.sandbox.BlindView()}
	}
	return []models.Tool{l.sandbox.View(facts.ImageEdgePixels, facts.ImagePixels)}
}

// forget drops what the Sandbox and Registry keep for a deleted Session.
func (l *Local) forget(session models.SessionID) {
	if l.reg != nil {
		l.reg.Forget(session)
	}
	if err := l.sandbox.Forget(session); err != nil {
		log.Printf("local: forget the Session %s: %v", session, err)
	}
}

// pinWith pins a workspace's snapshot for a Run.
func pinWith(reg *registry.Registry) func(models.SessionID, string) (func(), error) {
	return func(session models.SessionID, workspace string) (func(), error) {
		_, release, err := reg.Pin(session, workspace)
		return release, err
	}
}

// versionsWith are the versions and live context payloads of the workspace,
// rules, folder instructions, and skills a Session's Run is pinned to.
func versionsWith(reg *registry.Registry) func(models.SessionID) harness.Versions {
	return func(session models.SessionID) harness.Versions {
		snap := reg.Held(session)
		if snap == nil {
			return harness.Versions{}
		}
		return harness.Versions{
			Scope:           snap.Workspace,
			Workspace:       snap.WorkspaceVersion,
			Folders:         snap.FolderVersion,
			ContextHash:     snap.Hash,
			Rules:           snap.RuleVersions,
			AtomicRules:     snap.AtomicRuleVersions,
			PathRules:       snap.PathRuleVersions,
			Skills:          snap.SkillVersions,
			WorkspaceText:   snap.WorkspaceSection,
			FoldersText:     snap.FoldersText,
			SkillsText:      snap.SkillsText,
			ContextText:     snap.WorkspaceContext,
			RuleTexts:       snapshotRuleTexts(snap),
			AtomicRuleItems: snapshotAtomicItems(snap, snap.AtomicRuleVersions),
			PathRuleItems:   snapshotAtomicItems(snap, snap.PathRuleVersions),
			SkillDescs:      snapshotSkillDescs(snap),
		}
	}
}

func snapshotRuleTexts(snap *registry.Snapshot) map[string]string {
	out := make(map[string]string, len(snap.Rules))
	for _, r := range snap.Rules {
		if body, ok := snap.RuleBody(r.Path); ok {
			out[r.Path] = body
		}
	}
	return out
}

func matchPathRulesWith(reg *registry.Registry) func(models.SessionID, string) []rules.Rule {
	return func(session models.SessionID, targetPath string) []rules.Rule {
		snap := reg.Held(session)
		if snap == nil {
			return nil
		}
		return snap.MatchPathRules(targetPath)
	}
}

func snapshotAtomicItems(snap *registry.Snapshot, versions map[string]string) map[string]rules.Rule {
	out := make(map[string]rules.Rule, len(versions))
	for key := range versions {
		if r, ok := snap.AtomicRule(key); ok {
			out[key] = r
		}
	}
	return out
}

func snapshotSkillDescs(snap *registry.Snapshot) map[string]string {
	out := make(map[string]string, len(snap.Skills))
	for _, s := range snap.Skills {
		out[s.Name] = s.Description
	}
	return out
}

// describeWith lists the rules and skills a new Run in a workspace (or unbound
// when empty) would carry, and what is wrong with the person's files.
func describeWith(reg *registry.Registry, outside *web.Web) func(string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
	return func(workspace string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
		snap, err := reg.Current(workspace)
		if err != nil {
			return nil, nil, []string{err.Error()}
		}
		rules := make([]contract.RuleInfo, len(snap.Rules))
		for i, r := range snap.Rules {
			rules[i] = contract.RuleInfo{Layer: string(r.Layer), Path: r.Path, Bytes: int(r.Bytes)}
		}
		skills := make([]contract.SkillInfo, len(snap.Skills))
		for i, s := range snap.Skills {
			skills[i] = contract.SkillInfo{Name: s.Name, Description: s.Description, Layer: string(s.Layer), Path: s.Path, Bytes: int(s.Bytes)}
		}
		problems := slices.Clone(snap.Problems)
		if problem := outside.Problem(); problem != "" {
			problems = append(problems, problem)
		}
		return rules, skills, problems
	}
}

// taskSource shows the sandbox's background tasks in the Daemon's wire form.
type taskSource struct{ *sandbox.Sandbox }

// Tasks lists every task, newest first.
func (t taskSource) Tasks() []contract.TaskInfo {
	tasks := t.Sandbox.Tasks()
	out := make([]contract.TaskInfo, len(tasks))
	for i, task := range tasks {
		out[i] = contract.TaskInfo{
			ID: task.ID, Session: string(task.Session), Command: task.Command, PID: task.PID, Log: task.Log,
			StartedAt: task.StartedAt, EndedAt: task.EndedAt, Running: task.Running, ExitCode: task.ExitCode,
		}
	}
	return out
}
