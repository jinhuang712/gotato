// Package registry compiles the harness's configuration files (the rules
// every request carries and the skills the model loads when it needs one)
// into an immutable Snapshot per workspace. A Run pins one Snapshot from its
// start to its end, so its instruction never changes under it and the
// provider's prompt cache holds. A named Workspace is a workspace whose
// Snapshot also carries the rules and skills of the folders it binds. A change on disk counts at the next Pin: the
// Registry compares the files then, with no reload command and no watcher.
package registry

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Config says where rules and skills live, and how the base instruction is built.
type Config struct {
	// GlobalDir holds the Global AGENTS.md and skills/ when Source is nil.
	// Empty means no Global layer.
	GlobalDir string
	// Named gives the named Workspace whose directory a workspace path is, and
	// false for a plain folder, when Source is nil. It is asked at each Pin,
	// so a change of what a Workspace binds counts at the next Run. Nil means
	// no workspace is named.
	Named func(workspace string) (Named, bool)
	// Source loads rules and skills for a workspace from an external store
	// (such as a database) instead of scanning the local filesystem. When set,
	// workspace strings are passed verbatim without os.Stat.
	Source Source
	// BaseInstruction overrides GlobalInstruction() as the static top-level
	// system instruction shared across all Sessions. Empty uses
	// GlobalInstruction().
	BaseInstruction string
	// Subagents reports whether a Session has subagents: GlobalInstruction tells
	// one that has none nothing of them. Nil means that every Session has them.
	Subagents func(session models.SessionID) bool
	// DefaultWorkspace is the durable Gotato-owned default working directory
	// surfaced in the <workspace> block of unbound Sessions (workspace == "").
	DefaultWorkspace string
}

const (
	// maxCachedWorkspaces bounds idle workspace Snapshots retained in memory.
	maxCachedWorkspaces = 1024
	// maxLastSnapshots bounds unpinned per-Session last Snapshots retained in memory.
	maxLastSnapshots = 4096
)

// Registry hands out the Snapshot of each workspace and remembers which
// Snapshot each Session's Run holds.
type Registry struct {
	cfg        Config
	mu         sync.Mutex
	workspaces map[string]*workspaceEntry
	pins       map[models.SessionID]*pinned
	// last is the snapshot each Session's last Run held, for a Run that
	// starts with no pin.
	last map[models.SessionID]*Snapshot
}

// workspaceEntry is the current Snapshot of one workspace. build serializes
// its rebuilds; readers load current without it.
type workspaceEntry struct {
	build   sync.Mutex
	current atomic.Pointer[Snapshot]
}

// pinned is one Session's hold on a Snapshot.
type pinned struct {
	snap *Snapshot
	once sync.Once
}

// New returns a Registry over cfg.
func New(cfg Config) *Registry {
	return &Registry{cfg: cfg, workspaces: map[string]*workspaceEntry{}, pins: map[models.SessionID]*pinned{}, last: map[models.SessionID]*Snapshot{}}
}

// Pin gives the Snapshot for a workspace, rebuilt first when a file it was
// built from changed (each file's size and modification time, and the set of
// files), and counts one reader. The Session's pin replaces the one it had.
// release is idempotent.
func (r *Registry) Pin(session models.SessionID, workspace string) (snap *Snapshot, release func(), err error) {
	snap, err = r.Current(workspace)
	if err != nil {
		return nil, nil, err
	}
	p := &pinned{snap: snap}
	snap.readers.Add(1)
	r.mu.Lock()
	old := r.pins[session]
	r.pins[session] = p
	r.last[session] = snap
	r.pruneLastLocked(session)
	r.mu.Unlock()
	if old != nil {
		r.unpin(session, old)
	}
	return snap, func() { r.unpin(session, p) }, nil
}

// unpin drops one hold, once, and forgets it when it is still the
// Session's pin.
func (r *Registry) unpin(session models.SessionID, p *pinned) {
	p.once.Do(func() {
		p.snap.readers.Add(-1)
		r.mu.Lock()
		defer r.mu.Unlock()
		// [CONCURRENCY] a release of a replaced pin never drops the pin that replaced it.
		if r.pins[session] == p {
			delete(r.pins, session)
		}
	})
}

// Pinned is the Snapshot a Session's Run holds, or nil.
func (r *Registry) Pinned(session models.SessionID) *Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.pins[session]; p != nil {
		return p.snap
	}
	return nil
}

// Forget drops the last-held Snapshot cached for a deleted Session without
// disturbing an active Run pin.
func (r *Registry) Forget(session models.SessionID) {
	r.mu.Lock()
	delete(r.last, session)
	r.mu.Unlock()
}

func (r *Registry) pruneLastLocked(keep models.SessionID) {
	if len(r.last) <= maxLastSnapshots {
		return
	}
	for id := range r.last {
		if len(r.last) <= maxLastSnapshots {
			return
		}
		if id == keep || r.pins[id] != nil {
			continue
		}
		delete(r.last, id)
	}
}

// Held is the snapshot a Session's Run holds or, with no pin, the one its
// last Run held. A Run the runtime starts by itself for a message left in
// the queue has no pin, and goes on with the instruction of the Run before
// it.
func (r *Registry) Held(session models.SessionID) *Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.pins[session]; p != nil {
		return p.snap
	}
	return r.last[session]
}

// Current builds or reuses the Snapshot of a workspace without pinning it,
// for a settings view.
func (r *Registry) Current(workspace string) (*Snapshot, error) {
	if r.cfg.Source != nil {
		return r.currentFromSource(workspace)
	}
	if workspace == "" {
		return r.currentUnbound(), nil
	}
	abs, err := resolveWorkspaceDir(workspace)
	if err != nil {
		return nil, err
	}
	return r.currentLocal(abs), nil
}

func resolveWorkspaceDir(workspace string) (string, error) {
	abs, err := filepath.Abs(workspace)
	if err != nil {
		return "", fmt.Errorf("registry: resolve workspace %q: %w", workspace, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("registry: open workspace: %w", err)
	}
	// [CONTRACT] a workspace is a directory.
	if !info.IsDir() {
		return "", fmt.Errorf("registry: workspace %s is not a directory", abs)
	}
	return abs, nil
}

func (r *Registry) currentUnbound() *Snapshot {
	entry := r.entry("")
	entry.build.Lock()
	defer entry.build.Unlock()
	sc := scanAll(r.cfg.GlobalDir, "", nil)
	stamp := r.cfg.DefaultWorkspace + "\x00" + sc.stamp()
	if cur := entry.current.Load(); cur != nil && cur.stamp == stamp {
		r.recordWorkspace("", entry)
		return cur
	}
	snap := build("", r.baseInstruction(), r.cfg.DefaultWorkspace, sc)
	snap.stamp = stamp
	entry.current.Store(snap)
	r.recordWorkspace("", entry)
	return snap
}

func (r *Registry) currentLocal(abs string) *Snapshot {
	entry := r.entry(abs)
	entry.build.Lock()
	defer entry.build.Unlock()
	sc := scanAll(r.cfg.GlobalDir, abs, r.named(abs))
	if cur := entry.current.Load(); cur != nil && cur.stamp == sc.stamp() {
		r.recordWorkspace(abs, entry)
		return cur
	}
	snap := build(abs, r.baseInstruction(), r.cfg.DefaultWorkspace, sc)
	entry.current.Store(snap)
	r.recordWorkspace(abs, entry)
	return snap
}

func (r *Registry) baseInstruction() string {
	if r.cfg.BaseInstruction != "" {
		return r.cfg.BaseInstruction
	}
	return GlobalInstruction()
}

// instructionOf returns the instruction of session.
func (r *Registry) instructionOf(session models.SessionID) string {
	if r.cfg.BaseInstruction == "" && r.cfg.Subagents != nil && !r.cfg.Subagents(session) {
		return instructionWithoutSubagents()
	}
	return r.baseInstruction()
}

func (r *Registry) entry(workspace string) *workspaceEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.workspaces[workspace]
	if entry == nil {
		entry = &workspaceEntry{}
		r.workspaces[workspace] = entry
	}
	return entry
}

func (r *Registry) recordWorkspace(workspace string, entry *workspaceEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.workspaces[workspace] = entry
	if len(r.workspaces) <= maxCachedWorkspaces {
		return
	}
	for ws, candidate := range r.workspaces {
		if len(r.workspaces) <= maxCachedWorkspaces {
			return
		}
		if ws == workspace {
			continue
		}
		if cur := candidate.current.Load(); cur != nil && cur.Readers() == 0 {
			delete(r.workspaces, ws)
		}
	}
}

func (r *Registry) dropEmptyWorkspace(workspace string, entry *workspaceEntry) {
	r.mu.Lock()
	if r.workspaces[workspace] == entry && entry.current.Load() == nil {
		delete(r.workspaces, workspace)
	}
	r.mu.Unlock()
}

// ContextBuilder puts the static global instruction in front of every request
// of a pinned Session, leaving workspace binding, rules, folder instructions,
// and skills to the Session's append-only context stream so the top-level
// prefix stays invariant across workspaces, hot reloads, and compactions. A
// Session that never pinned keeps the instruction the request came with.
func (r *Registry) ContextBuilder() core.ContextBuilder {
	base := core.FullHistoryContext()
	return core.ContextBuilderFunc(func(ctx context.Context, snapshot core.ContextSnapshot) (core.ModelContext, error) {
		built, err := base.Build(ctx, snapshot)
		if err != nil {
			return built, err
		}
		if r.Held(snapshot.SessionID) != nil {
			built.SystemInstructions, built.System = r.instructionOf(snapshot.SessionID), nil
		} else if built.SystemInstructions == "" && len(built.System) == 0 && len(snapshot.Messages) > 0 {
			built.SystemInstructions = r.instructionOf(snapshot.SessionID)
		}
		built.Messages = leadWithSetting(built.Messages)
		return built, nil
	})
}

// leadWithSetting moves the notices that say what a Session works with ahead of
// the prompt they were committed after. The model then answers the prompt last,
// and Sessions in the same workspace share a byte-identical prefix up to their
// first prompt. A notice stands behind its prompt before a request holds either,
// so no request changes what an earlier one sent.
func leadWithSetting(msgs []models.Message) []models.Message {
	out := slices.Clone(msgs)
	for i := 0; i < len(out); i++ {
		if !isPrompt(out[i]) {
			continue
		}
		prompt, end := out[i], i+1
		for end < len(out) && isSetting(out[end]) {
			end++
		}
		copy(out[i:], out[i+1:end])
		i = end - 1
		out[i] = prompt
	}
	return out
}

// isSetting reports whether m is a notice of the workspace or of the tools.
func isSetting(m models.Message) bool {
	return m.Role == models.RoleNotice && m.Notice != nil &&
		(m.Notice.Kind == contract.LetterWorkspaceContext || m.Notice.Kind == contract.LetterToolsOffered)
}

// isPrompt reports whether m is a message of the person, and not text the
// runtime writes in a user turn.
func isPrompt(m models.Message) bool {
	if m.Role != models.RoleUser {
		return false
	}
	for _, p := range m.Parts {
		if _, tagged := p.Metadata[core.MetaTag]; tagged {
			return false
		}
	}
	return true
}
