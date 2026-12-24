// Package local assembles the harness's services into the one a desk runs: the
// Shared Sandbox, the tools of the web, the Service Registry, the named
// Workspaces and the protocol tools behind one Harness, all in one process, with
// the extension the program gives it, such as the MCP servers. The Daemon and
// the headless command start here, so both run the same Agent with the same
// tools.
package local

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness"
	"github.com/jinhuang712/gotato/harness/accounts"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/experimental"
	"github.com/jinhuang712/gotato/harness/internal/folder"
	"github.com/jinhuang712/gotato/harness/internal/refusal"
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
// data directory, or under a temporary one when there is none.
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
	account *accounts.Accounts
	// tools is the extension the harness was given; nil is none.
	tools harness.ToolProvider
	// roots is where the services keep what they write.
	roots roots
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
	// LookPath adds the ending the system gives a program.
	if _, err := exec.LookPath(filepath.Join(dir, "gotato")); err != nil {
		return ""
	}
	return dir
}

// New assembles the harness's services.
func New(cfg Config) (*Local, error) {
	l := &Local{tools: cfg.ToolProvider}
	if err := l.assemble(cfg); err != nil {
		return nil, errors.Join(err, l.closeServices())
	}
	return l, nil
}

// assemble is New, and leaves what it built open when it fails.
func (l *Local) assemble(cfg Config) error {
	var err error
	if l.roots, err = rootsOf(cfg.DataDir); err != nil {
		return err
	}
	named := workspaces.New(workspaces.Config{GlobalDir: cfg.GlobalDir})
	defaultWS := filepath.Join(l.roots.base, defaultWorkspaceDir)
	// What asks the Harness here is built before it, and runs once harness.New
	// has set it through Config.Ready.
	l.sandbox, err = sandbox.New(sandbox.Config{
		DataDir:          l.roots.base,
		ScratchDir:       filepath.Join(l.roots.base, scratchDir),
		DefaultWorkspace: defaultWS,
		Workspace:        func(session models.SessionID) (string, error) { return l.Workspace(session) },
		Folders:          foldersWith(named),
		CommandDir:       commandDir(),
	})
	if err != nil {
		return fmt.Errorf("local: start the sandbox: %w", err)
	}
	l.reg = registry.New(registry.Config{
		GlobalDir: cfg.GlobalDir, Named: namedWith(named), DefaultWorkspace: defaultWS,
		Subagents: l.hasSubagents,
	})
	l.account = accounts.New(accounts.Config{Dir: cfg.GlobalDir, CatalogDir: cfg.DataDir, ChatGPT: cfg.ChatGPT})
	outside := web.New(web.Config{Dir: cfg.GlobalDir, Key: l.account.Key, Keep: l.sandbox.Keep})
	if _, err := harness.New(l.harnessConfig(cfg, services{named: named, outside: outside})); err != nil {
		return fmt.Errorf("local: start the harness: %w", err)
	}
	return nil
}

// services are what the Harness is given beside the Sandbox and the Registry,
// which Local keeps.
type services struct {
	named   *workspaces.Store
	outside *web.Web
}

func (l *Local) harnessConfig(cfg Config, d services) harness.Config {
	ruleSvc, proposalSvc := l.newRuleServices(cfg, d.named)
	// update_session asks the Harness who gave a Session's title.
	byPerson := func(session models.SessionID) bool { return l.TitleByPerson(session) }
	return harness.Config{
		DataDir: cfg.DataDir, GlobalDir: cfg.GlobalDir, Version: cfg.Version, Socket: cfg.Socket, Instance: cfg.Instance, Peers: cfg.Peers,
		Ready:            func(h *harness.Harness) { l.Harness = h },
		Models:           l.account,
		NewModel:         cfg.NewModel,
		Tools:            l.sandbox.Tools(),
		InternalTools:    append(d.outside.Tools(), protocol.UpdateSession(byPerson)),
		SessionTools:     func(session models.SessionID) []models.Tool { return protocol.Skills(l.reg.Held(session)) },
		ContextBuilder:   l.reg.ContextBuilder(),
		ModelTools:       l.modelTools,
		Pin:              pinWith(l.reg),
		Versions:         versionsWith(l.reg),
		MatchPathRules:   matchPathRulesWith(l.reg),
		Describe:         describeWith(l.reg, d.outside),
		FilesDir:         filepath.Join(l.roots.base, filesDir),
		DescribeFile:     sandbox.DescribeFile,
		Tasks:            l.sandbox,
		Workspaces:       d.named,
		Rules:            ruleSvc,
		Proposals:        proposalSvc,
		Experimental:     experimental.New(cfg.GlobalDir),
		ResolveWorkspace: localWorkspace,
		NameWorkspace:    folder.Real,
		ToolProvider:     cfg.ToolProvider,
		Forget:           l.forget,
		SweepScratch:     l.sandbox.Sweep,
	}
}

func (l *Local) newRuleServices(cfg Config, named *workspaces.Store) (harness.RulesService, harness.ProposalService) {
	return &localRules{globalDir: cfg.GlobalDir, reg: l.reg, named: named},
		localProposals{Store: proposals.New(cfg.DataDir, cfg.GlobalDir), named: named}
}

// Close closes the Harness, waits for a renewal of a sign-in that is under way,
// closes the ToolProvider whose servers the Harness held, stops every
// background task, and removes a temporary data directory.
func (l *Local) Close(ctx context.Context) error {
	return errors.Join(l.Harness.Close(ctx), l.account.Close(ctx), l.closeServices())
}

// closeServices closes what New took over or built, as far as it came.
func (l *Local) closeServices() error {
	err := closeTools(l.tools)
	if l.sandbox != nil {
		err = errors.Join(err, l.sandbox.Close())
	}
	if l.roots.temporary {
		err = errors.Join(err, os.RemoveAll(l.roots.base))
	}
	return err
}

// closeTools closes a ToolProvider, if there is one.
func closeTools(tools harness.ToolProvider) error {
	if tools == nil {
		return nil
	}
	return tools.Close()
}

// localWorkspace is the real path of the folder a person named for a desk
// Session, or "" for an unbound one.
func localWorkspace(asked string) (string, error) {
	if asked == "" {
		return "", nil
	}
	workspace, err := folder.Resolve(asked)
	// [CONTRACT] a desk Session's tools work in a directory that exists.
	if failed, ok := errors.AsType[*fs.PathError](err); ok {
		return "", models.ErrorOf(models.CodeInvalidArgument, "local: workspace "+failed.Path+" cannot be used: "+failed.Err.Error())
	}
	if err != nil {
		return "", models.ErrorOf(models.CodeInvalidArgument, "local: workspace "+err.Error())
	}
	return workspace, nil
}

// roots is where the services of a Local keep what they write.
type roots struct {
	// base holds the Scratchpads, the default workspace and the files messages
	// carried, in a directory each.
	//
	// [DATA-LOSS] the workspace lies beside the Scratchpads and not among them, where a sweep would remove it.
	base string
	// temporary says that base is made for this Local alone, which removes it.
	temporary bool
}

// rootsOf returns the roots in dataDir, or in a new temporary directory when it
// is empty.
func rootsOf(dataDir string) (roots, error) {
	if dataDir != "" {
		return roots{base: dataDir}, nil
	}
	temp, err := os.MkdirTemp("", "gotato-scratch-")
	if err != nil {
		return roots{}, fmt.Errorf("local: make a temporary data directory: %w", err)
	}
	return roots{base: temp, temporary: true}, nil
}

// hasSubagents reports whether the Session has subagents, for the instruction
// that tells of them.
func (l *Local) hasSubagents(session models.SessionID) bool {
	// [LIMITATION] a Session that cannot be read keeps the instruction as nearly all have it: the tools themselves are refused then.
	off, err := l.SubagentsDisabled(session)
	return err != nil || !off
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
	l.reg.Forget(session)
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
			Rules:           snap.InstructionVersions,
			AtomicRules:     snap.RuleVersions,
			PathRules:       snap.PathRuleVersions,
			Skills:          snap.SkillVersions,
			WorkspaceText:   snap.WorkspaceSection,
			FoldersText:     snap.FoldersText,
			SkillsText:      snap.SkillsText,
			ContextText:     snap.WorkspaceContext,
			RuleTexts:       snapshotRuleTexts(snap),
			AtomicRuleItems: snapshotAtomicItems(snap, snap.RuleVersions),
			PathRuleItems:   snapshotAtomicItems(snap, snap.PathRuleVersions),
			SkillDescs:      snapshotSkillDescs(snap),
		}
	}
}

func snapshotRuleTexts(snap *registry.Snapshot) map[string]string {
	out := make(map[string]string, len(snap.InstructionFiles))
	for _, f := range snap.InstructionFiles {
		out[f.Path] = f.Text
	}
	return out
}

// snapshotAtomicItems are the rules of the snapshot that versions names by key.
func snapshotAtomicItems(snap *registry.Snapshot, versions map[string]string) map[string]rules.Rule {
	out := make(map[string]rules.Rule, len(versions))
	for _, r := range snap.Rules {
		if _, ok := versions[r.Key]; ok {
			out[r.Key] = r.Clone()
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

// matchPathRulesWith are the rules of a Session's pinned snapshot that apply to
// a path.
func matchPathRulesWith(reg *registry.Registry) func(models.SessionID, string) []rules.Rule {
	return func(session models.SessionID, targetPath string) []rules.Rule {
		snap := reg.Held(session)
		if snap == nil {
			return nil
		}
		return snap.MatchPathRules(targetPath)
	}
}

// describeWith lists the rules and skills a new Run in a workspace (or unbound
// when empty) would carry, and what is wrong with the person's files.
func describeWith(reg *registry.Registry, outside *web.Web) func(string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
	return func(workspace string) ([]contract.RuleInfo, []contract.SkillInfo, []string) {
		snap, err := reg.Current(workspace)
		if err != nil {
			return nil, nil, []string{refusal.Text(err)}
		}
		ruleInfos := make([]contract.RuleInfo, len(snap.InstructionFiles))
		for i, r := range snap.InstructionFiles {
			ruleInfos[i] = contract.RuleInfo{Layer: string(r.Layer), Path: r.Path, Bytes: int(r.Bytes)}
		}
		skillInfos := make([]contract.SkillInfo, len(snap.Skills))
		for i, s := range snap.Skills {
			skillInfos[i] = contract.SkillInfo{Name: s.Name, Description: s.Description, Layer: string(s.Layer), Path: s.Path, Bytes: int(s.Bytes)}
		}
		problems := slices.Clone(snap.Problems)
		if problem := outside.Problem(); problem != "" {
			problems = append(problems, problem)
		}
		return ruleInfos, skillInfos, problems
	}
}
