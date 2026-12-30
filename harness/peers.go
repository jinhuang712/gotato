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

// silentPeerBackoff skips re-probing an unresponsive peer briefly while keeping
// its last-known Session ownership intact.
// [LIVENESS] one frozen peer Daemon must not stall every Session request behind repeated timeouts.
const silentPeerBackoff = 5 * time.Second

type silentPeer struct {
	until   time.Time
	younger bool
}

// peers is what the Harness knows of the other Daemons on the same Sessions.
// A desk has two after an upgrade, or when the window and the headless command
// run side by side. Each Session runs in one of them, and a request for a
// Session that runs in another is forwarded there, so a Client talks to one
// Daemon and sees every Run.
type peers struct {
	mu sync.Mutex
	// inFlight coalesces concurrent look calls so requests share one peer probe.
	inFlight      chan struct{}
	inFlightFresh bool
	lookSeq       uint64
	// silentUntil suppresses repeated probes of an unresponsive peer until its
	// backoff elapses while remembering whether it was a younger Daemon.
	silentUntil map[string]silentPeer
	// youngerSockets tracks sockets observed as younger so backoff preserves schedule ownership.
	youngerSockets map[string]bool
	// at holds the Sessions that run in another Daemon, by ID.
	at map[string]peerRun
	// daemons are the sockets of the other Daemons, by the last look, and dead those
	// that nobody listened on. Both are nil before the first look.
	daemons, dead map[string]bool
	// left says that a Daemon said it is gone since the last look (sayGone).
	left bool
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

// heardGone notes that another Daemon said it is gone. The next look acts on it:
// [CONCURRENCY] the request that says so may come as Close waits for h.work, so it starts nothing there itself.
func (p *peers) heardGone() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.left = true
}

// take keeps what a look found in place of what the last one did, and returns the
// Daemons that were there since the last one, by socket: those that it found, and
// one that came after it and is gone again. That one left a dead socket when it was
// killed. When it ended by itself it said so, and has no socket here.
// [LIMITATION] one that ended unseen and did not get through to this Daemon is not noticed. What it left is found at the next look at every Session.
func (p *peers) take(found peerLook) (were map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	first := p.daemons == nil
	were = map[string]bool{}
	maps.Copy(were, p.daemons)
	for socket := range found.dead {
		// The look for reports that this Daemon starts with comes after its first look at the others.
		if !first && !p.dead[socket] {
			were[socket] = true
		}
	}
	if p.left {
		// [DATA-LOSS] also one that a look found: its Runs may have ended after its socket was gone, and the look for reports at that time.
		were[""] = true
	}
	p.left = false
	for id, run := range found.at {
		if _, silent := found.silent[run.socket]; silent {
			// [CONCURRENCY] a Daemon that gave no answer is known as it was before the look, and clearPaused may have heard since that its pause is over.
			run.byPerson = run.byPerson && p.at[id].byPerson
			found.at[id] = run
		}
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

type lookMode uint8

const (
	lookCached lookMode = iota
	lookFreshMode
)

// look asks the other Daemons which Sessions they run, and acts on what
// changed: the Clients are told, and a stream read in the wrong place moves.
func (h *Harness) look(ctx context.Context) {
	h.probe(ctx, lookCached)
}

// lookFresh probes peers bypassing silent-peer backoff and ensures the probe
// starts after this call arrived, so control paths never act on stale ownership.
func (h *Harness) lookFresh(ctx context.Context) {
	h.probe(ctx, lookFreshMode)
}

func (h *Harness) probe(ctx context.Context, mode lookMode) {
	if h.cfg.Peers == nil {
		return
	}
	p := &h.peers
	arrived := p.currentSeq()
	for {
		before, tasksBefore, silent, youngerBefore, done, wait := p.beginLook(mode, arrived)
		if done == nil {
			if !waitForLook(ctx, wait, mode) {
				return
			}
			continue
		}
		defer p.finishLook(done)
		// [LIVENESS] the shared probe uses h.ctx so one caller canceling does not abort the look for waiters.
		found := h.askPeers(h.ctx, before, silent, youngerBefore)
		h.applyPeerLook(before, tasksBefore, found)
		return
	}
}

func (p *peers) currentSeq() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lookSeq
}

func waitForLook(ctx context.Context, wait <-chan struct{}, mode lookMode) (retry bool) {
	if wait == nil {
		return false
	}
	select {
	case <-wait:
		return mode == lookFreshMode
	case <-ctx.Done():
		return false
	}
}

// beginLook claims the active look slot, or returns wait when another
// goroutine is already probing peers. In lookFreshMode, callers only join a
// fresh look that started after arrived; returning wait==nil means one already
// completed after arrived.
func (p *peers) beginLook(mode lookMode, arrived uint64) (before map[string]peerRun, tasksBefore int, silent map[string]silentPeer, younger map[string]bool, done, wait chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inFlight != nil {
		return nil, 0, nil, nil, nil, p.inFlight
	}
	if mode == lookFreshMode && p.lookSeq > arrived && p.inFlightFresh {
		return nil, 0, nil, nil, nil, nil
	}
	done = make(chan struct{})
	p.lookSeq++
	p.inFlight, p.inFlightFresh = done, mode == lookFreshMode
	if mode == lookCached {
		silent = maps.Clone(p.silentUntil)
	}
	return p.at, p.tasks, silent, maps.Clone(p.youngerSockets), done, nil
}

// finishLook releases the active look slot and wakes all coalesced waiters.
func (p *peers) finishLook(done chan struct{}) {
	p.mu.Lock()
	p.inFlight = nil
	p.mu.Unlock()
	close(done)
}

// applyPeerLook commits the result of a peer probe and notifies clients.
func (h *Harness) applyPeerLook(before map[string]peerRun, tasksBefore int, found peerLook) {
	p := &h.peers
	at, tasks := found.at, found.tasks
	p.updateBackoff(found)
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

// updateBackoff records backoff deadlines for unresponsive peers and clears
// sockets that answered or disappeared.
func (p *peers) updateBackoff(found peerLook) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.youngerSockets = maps.Clone(found.youngerSockets)
	if len(found.silent) == 0 && len(p.silentUntil) == 0 {
		return
	}
	next := make(map[string]silentPeer, len(found.silent))
	maps.Copy(next, found.silent)
	p.silentUntil = next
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
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		h.look(r.Context())
	} else {
		h.lookFresh(r.Context())
	}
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
