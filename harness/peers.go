package harness

import (
	"context"
	"maps"
	"net/http"
	"sync"
	"time"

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
	// daemons are the sockets of the other Daemons, by the last look, and dead those
	// that nobody listened on. Both are nil before the first look.
	daemons, dead map[string]bool
	// visited is when a Daemon that no look has found asked this one what it runs, and
	// zero without one.
	visited time.Time
	// tasks counts the background tasks that run in the other Daemons.
	tasks int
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

// visitLapse is how long after its last question a Daemon that no look has found
// counts as gone. One that is there asks at each of its own looks.
const visitLapse = 2 * lookEvery

// visit notes that another Daemon asked this one what it runs.
func (p *peers) visit() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.visited = time.Now()
}

// take keeps what a look found in place of what the last one did, and returns the
// Daemons that were there since the last one, by socket: those that it found, and
// one that came after it and is gone again. That one left a dead socket when it was
// killed. When it ended by itself, all that tells of it is that it asked this Daemon
// what it runs, as each does once it starts, and it has no socket here.
// [LIMITATION] beside another Daemon that asks too, one that ended by itself unseen is not told apart. What it left is found as a Run of the parent ends.
func (p *peers) take(found peerLook) (were map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	first, alone := p.daemons == nil, len(p.daemons) == 0 && !found.answers
	were = map[string]bool{}
	maps.Copy(were, p.daemons)
	for socket := range found.dead {
		// The look for reports that this Daemon starts with comes after its first look at the others.
		if !first && !p.dead[socket] {
			were[socket] = true
		}
	}
	lapsed := !p.visited.IsZero() && time.Since(p.visited) >= visitLapse
	if lapsed && alone && len(were) == 0 {
		were[""] = true
	}
	if lapsed || !alone || len(were) > 0 {
		p.visited = time.Time{}
	}
	p.at, p.tasks, p.daemons, p.dead = found.at, found.tasks, found.daemons, found.dead
	return were
}

// any reports whether another Daemon is there, by the last look.
func (p *peers) any() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.daemons) > 0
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
	were := p.take(found)
	h.sched.leftToYounger.Store(found.younger)
	if len(found.daemons) > 0 {
		// A schedule made in one Daemon runs in the younger one, which learns of it from the file alone.
		h.sched.poke()
	}
	for id, run := range before {
		if at[id].socket != run.socket {
			h.sessions.unsettle(id)
		}
	}
	h.takeOverReports(were, found.daemons)
	// Every look moves them, also one that changed nothing: a stream may have opened by the look before.
	h.moveStreams()
	if !maps.Equal(before, at) {
		h.hub.send(contract.NoticeSessions)
	}
	if tasks != tasksBefore {
		h.hub.send(contract.NoticeTasks)
	}
}

// takeOverReports gives the reports that a Daemon of before left, which is not
// among now any more. One that is there gives those of its helpers itself.
func (h *Harness) takeOverReports(before, now map[string]bool) {
	for socket := range before {
		if !now[socket] && !h.isDraining() {
			h.reports.daemonWent()
			h.work.Go(func() { h.reconcilePendingNotifies("") })
			return
		}
	}
}

// runElsewhere is the Session as another Daemon runs it, by the last look, or
// none when no other does or this one does.
func (h *Harness) runElsewhere(id string) peerRun {
	if h.isAdmitted(id) {
		return peerRun{}
	}
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	return h.peers.at[id]
}

// deskPlace looks now, and returns the other Daemon that runs the Session of the
// request, or here.
func (h *Harness) deskPlace(r *http.Request) place {
	id := r.PathValue("id")
	// [LIVENESS] a forwarded request is served where it arrives, so two Daemons never send one back and forth.
	if h.cfg.Peers == nil || isForwarded(r) || h.isAdmitted(id) {
		return place{}
	}
	h.look(r.Context())
	if run := h.runElsewhere(id); run.socket != "" {
		return peerPlace(run.socket)
	}
	return place{}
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

// stopTaskElsewhere stops a background task of another Daemon.
func (h *Harness) stopTaskElsewhere(ctx context.Context, id string) error {
	return h.askWhoHasTask(ctx, stopAskTimeout, peerRequest{method: http.MethodPost, path: routeOf(contract.RouteStopTask, id)})
}

// taskOutputElsewhere reads the output of a background task of another Daemon,
// which path asks for.
func (h *Harness) taskOutputElsewhere(ctx context.Context, path string) (contract.TaskOutput, error) {
	var out contract.TaskOutput
	err := h.askWhoHasTask(ctx, askTimeout, peerRequest{method: http.MethodGet, path: path, into: &out})
	return out, err
}

// askWhoHasTask sends a request for a background task to the other Daemons until
// one has it, which may take as long as within to answer. It fails with errNoTask
// when none has the task, and otherwise as the one that has it did.
func (h *Harness) askWhoHasTask(ctx context.Context, within time.Duration, request peerRequest) error {
	var failed error = errNoTask
	if h.cfg.Peers == nil {
		return failed
	}
	for _, socket := range h.cfg.Peers() {
		err := askWithin(ctx, within, socket, request)
		if err == nil {
			return nil
		}
		if !isGone(err) && !isNotFound(err) {
			failed = err
		}
	}
	return failed
}

// stopTasksOf stops the background tasks that a deleted Session left in other
// Daemons, which would keep those alive with nothing to show for it.
func (h *Harness) stopTasksOf(ctx context.Context, session string) {
	for _, task := range h.tasksElsewhere(ctx) {
		if task.Session == session && task.Running {
			_ = h.stopTaskElsewhere(ctx, task.ID)
		}
	}
}
