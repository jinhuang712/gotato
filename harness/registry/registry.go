// Package registry compiles what the person wrote for the Agent (files of
// instructions, rules, and the skills the model loads when it needs one) into an
// immutable Snapshot per workspace. A Run pins one Snapshot from its start to its
// end, so its instruction never changes under it and the provider's prompt cache
// holds. A named Workspace is a workspace whose Snapshot also carries what the
// folders it binds hold.
//
// A Source describes a workspace by its documents: the files of the desk, or the
// store of a service. The Registry reads it at each Pin and compiles anew when a
// document changed, with no reload command and no watcher.
package registry

import (
	"fmt"
	"sync"
	"sync/atomic"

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
	// Source describes a workspace from an external store (such as a database).
	// Nil reads the files under GlobalDir and in the workspace, which is then
	// the real path of a directory.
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
	source     Source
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
	source := cfg.Source
	if source == nil {
		source = localSource{globalDir: cfg.GlobalDir, named: cfg.Named}
	}
	return &Registry{cfg: cfg, source: source, workspaces: map[string]*workspaceEntry{}, pins: map[models.SessionID]*pinned{}, last: map[models.SessionID]*Snapshot{}}
}

// Pin gives the Snapshot for a workspace, compiled anew first when a document it
// was made of changed, and counts one reader. The Session's pin replaces the one it had.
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

// pruneLastLocked drops the last Snapshot of Sessions that no Run holds, over
// the bound.
//
// [LIVENESS] a Daemon that serves many Sessions keeps a bounded number of them. A Session whose Snapshot went goes on with the base instruction until its next pin.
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
	entry := r.entry(workspace)
	entry.build.Lock()
	defer entry.build.Unlock()
	data, err := r.source.Load(workspace)
	if err != nil {
		r.dropEmptyWorkspace(workspace, entry)
		return nil, fmt.Errorf("registry: load workspace %q: %w", workspace, err)
	}
	snap, stamp := entry.current.Load(), data.stamp()
	if snap == nil || snap.stamp != stamp {
		snap = r.compile(workspace, stamp, data)
		entry.current.Store(snap)
	}
	r.keepWorkspace(workspace, entry)
	return snap, nil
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

// keepWorkspace puts entry back in the map, from which another workspace may have
// dropped it while it had no Snapshot in use, and drops idle ones over the bound.
//
// [LIVENESS] a Daemon that serves many workspaces keeps a bounded number of Snapshots. Which idle one goes does not matter, since it is compiled again when it is asked for.
func (r *Registry) keepWorkspace(workspace string, entry *workspaceEntry) {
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

// dropEmptyWorkspace forgets a workspace that never loaded, so a name that does
// not exist leaves nothing behind.
func (r *Registry) dropEmptyWorkspace(workspace string, entry *workspaceEntry) {
	r.mu.Lock()
	if r.workspaces[workspace] == entry && entry.current.Load() == nil {
		delete(r.workspaces, workspace)
	}
	r.mu.Unlock()
}
