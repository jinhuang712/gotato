package harness

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
)

// lookEvery is how often the Harness looks at the other Daemons.
const lookEvery = time.Second

// peers is what the Harness knows of the other Daemons on the same Sessions.
// A desk has two after an upgrade, or when the window and the headless command
// run side by side. Each Session runs in one of them, and a request for a
// Session that runs in another is forwarded there, so a Client talks to one
// Daemon and sees every Run.
type peers struct {
	// looking lets one look go at a time.
	looking sync.Mutex

	mu sync.Mutex
	// at holds the Sessions that run in another Daemon, by ID.
	at map[string]peerRun
	// tasks counts the background tasks that run in the other Daemons.
	tasks int
	// younger says that another Daemon started after this one.
	younger bool
	// streams are the Session streams open here for Clients.
	streams map[*openStream]struct{}
}

// peerRun is a Session that runs in another Daemon: the Daemon's socket, and
// the title and the pause it shows. The zero value is none.
type peerRun struct {
	socket string
	title  string
	pause  string
	// byPerson says a person paused it with the helpers it depends on
	// (contract.Status.Paused).
	byPerson bool
}

// hasYounger reports whether another Daemon started after this one, by the last
// look.
func (p *peers) hasYounger() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.younger
}

// clearPaused forgets that the Daemon at socket shows root as paused by a person.
func (p *peers) clearPaused(root, socket string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if run, ok := p.at[root]; ok && run.socket == socket && run.byPerson {
		// [CONCURRENCY] at is read outside mu by look, so replace it copy-on-write.
		next := maps.Clone(p.at)
		run.byPerson = false
		next[root] = run
		p.at = next
	}
}

// pausedOf lists those of ids that a person paused with their helpers in
// another Daemon, by the last look.
func (p *peers) pausedOf(ids []string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var paused []string
	for _, id := range ids {
		if p.at[id].byPerson {
			paused = append(paused, id)
		}
	}
	return paused
}

// anyPaused reports whether pausedOf lists any Session at all.
func (p *peers) anyPaused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, run := range p.at {
		if run.byPerson {
			return true
		}
	}
	return false
}

// lookAround looks at the other Daemons until the Harness closes.
func (h *Harness) lookAround() {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-tick.C:
			h.look(h.ctx)
		}
	}
}

// look asks the other Daemons which Sessions they run, and acts on what
// changed: the Clients are told, and a stream read in the wrong place moves.
func (h *Harness) look(ctx context.Context) {
	if h.cfg.Peers == nil {
		return
	}
	p := &h.peers
	p.looking.Lock()
	defer p.looking.Unlock()
	p.mu.Lock()
	before, tasksBefore := p.at, p.tasks
	p.mu.Unlock()
	found := h.askPeers(ctx, before)
	at, tasks := found.at, found.tasks
	p.mu.Lock()
	p.at, p.tasks, p.younger = at, tasks, found.younger
	p.mu.Unlock()
	if found.any {
		// A schedule made in one Daemon runs in the younger one, which learns of it from the file alone.
		h.orch.sched.poke()
	}
	for id, run := range before {
		if at[id].socket != run.socket {
			h.settler.unsettle(id)
		}
	}
	// Every look moves them, also one that changed nothing: a stream may have opened by the look before.
	h.moveStreams()
	if !maps.Equal(before, at) {
		h.hub.send(contract.NoticeSessions)
	}
	if tasks != tasksBefore {
		h.hub.send(contract.NoticeTasks)
	}
}

// runElsewhere is the Session as another Daemon runs it, by the last look, or
// none when no other does or this one does.
func (h *Harness) runElsewhere(id string) peerRun {
	if h.isRunning(id) {
		return peerRun{}
	}
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	return h.peers.at[id]
}

// elsewhere looks now, and returns the socket of the other Daemon that runs
// the Session of the request, or "" when the request is to be served here.
func (h *Harness) elsewhere(r *http.Request) string {
	id := r.PathValue("id")
	// [LIVENESS] a forwarded request is served where it arrives, so two Daemons never send one back and forth.
	if isForwarded(r) || h.isRunning(id) {
		return ""
	}
	h.look(r.Context())
	return h.runElsewhere(id).socket
}

// isForwarded reports whether another Daemon sent the request here.
func isForwarded(r *http.Request) bool { return r.Header.Get(httpapi.ForwardedHeader) != "" }

// whereItRuns serves a request for a Session in the Daemon that runs it: next
// when that is this one or none.
func (h *Harness) whereItRuns(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if socket := h.elsewhere(r); socket != "" && forward(w, r, socket) {
			if r.Method != http.MethodGet {
				// The other Daemon told its own Clients of what changed.
				h.hub.send(contract.NoticeSessions)
			}
			return
		}
		if h.forwardRemote(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// tasksElsewhere lists the background tasks of the other Daemons.
func (h *Harness) tasksElsewhere(ctx context.Context) []contract.TaskInfo {
	if h.cfg.Peers == nil {
		return nil
	}
	var tasks []contract.TaskInfo
	for _, socket := range h.cfg.Peers() {
		var list contract.TaskList
		if status, err := statusOf(ctx, socket); err != nil || status.DataDir != h.cfg.DataDir {
			continue
		}
		if ask(ctx, socket, http.MethodGet, contract.RouteTasks, &list) == nil {
			tasks = append(tasks, list.Tasks...)
		}
	}
	return tasks
}

// stopTaskElsewhere stops a background task of another Daemon, and reports
// whether one had it.
func (h *Harness) stopTaskElsewhere(ctx context.Context, id string) bool {
	if h.cfg.Peers == nil {
		return false
	}
	return slices.ContainsFunc(h.cfg.Peers(), func(socket string) bool {
		return ask(ctx, socket, http.MethodPost, routeOf(contract.RouteStopTask, id), nil) == nil
	})
}

// taskOutputElsewhere reads the output of a background task of another Daemon,
// which path asks for. It fails with errNoTask when none has the task.
func (h *Harness) taskOutputElsewhere(ctx context.Context, path string) (contract.TaskOutput, error) {
	var failed error = errNoTask
	if h.cfg.Peers == nil {
		return contract.TaskOutput{}, failed
	}
	for _, socket := range h.cfg.Peers() {
		var out contract.TaskOutput
		err := ask(ctx, socket, http.MethodGet, path, &out)
		if err == nil {
			return out, nil
		}
		if !isGone(err) && !isNotFound(err) {
			failed = err
		}
	}
	return contract.TaskOutput{}, failed
}

// stopTasksOf stops the background tasks that a deleted Session left in other
// Daemons, which would keep those alive with nothing to show for it.
func (h *Harness) stopTasksOf(ctx context.Context, session string) {
	for _, task := range h.tasksElsewhere(ctx) {
		if task.Session == session && task.Running {
			h.stopTaskElsewhere(ctx, task.ID)
		}
	}
}
