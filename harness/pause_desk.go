package harness

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file carries a person's pause to the other Daemons of the desk: a Session
// and its helpers may run in several, and each pauses its own Runs.

const (
	// pauseAskTimeout bounds how long another Daemon may take to pause or resume
	// its part.
	pauseAskTimeout = 3 * time.Second
	// pauseNewHeader says in an answer to another Daemon that the pause is new
	// here, so that one takes back no pause it did not make.
	pauseNewHeader = "Gotato-Pause-New"
)

// servesDesk reports whether the request is for every Daemon of the desk, and
// not for this one alone.
// [LIVENESS] a forwarded request stays where it arrives, so two Daemons never send one back and forth.
func (h *Harness) servesDesk(r *http.Request) bool {
	return h.cfg.Peers != nil && !isForwarded(r)
}

// heldRemotely answers the request when the Session runs on a remote Instance,
// which is no Daemon of the desk, and reports whether it did.
func (h *Harness) heldRemotely(w http.ResponseWriter, r *http.Request) bool {
	return h.multiInstance() && h.deskPlace(r).isHere() && h.servedByWriter(w, r, routeChanges)
}

// errOlderDaemon refuses a pause that would leave a part of the work going.
var errOlderDaemon = models.ErrorOf(models.CodeInvalidState, "harness: a Daemon of an older version runs a part of this work and cannot pause it")

// deskPause is where one person's pause of root is new.
type deskPause struct {
	root string
	// here is this Daemon, and sockets are the others.
	here    pauseMade
	sockets []string
}

// pauseDesk is a person's pause of root in this Daemon and the others. It fails
// when nothing under root goes in any, or when one cannot pause its part; what is
// new of the pause is then taken back everywhere.
// [LIMITATION] desk is of this Daemon alone: a pause sent here and a resume sent to another Daemon at the same moment can leave a part paused, which either of them settles when it is asked again.
func (h *Harness) pauseDesk(ctx context.Context, root string) error {
	defer h.pauses.desk.lock(root)()
	// [CONCURRENCY] keep Status.Paused quiet until every peer agrees, and pause a remote root last, so no peer can auto-join a pause that rolls back.
	releasePending := h.pauses.holdPending(personHold(root))
	defer releasePending()
	mine, here := h.pause(ctx, personHold(root), root, "")
	if !nothingGoes(here) {
		return here
	}
	made, reached := deskPause{root: root, here: mine}, false
	sockets := orderRootLast(h.peersAtWork(ctx), h.runElsewhere(root).socket)
	for _, socket := range sockets {
		isNew, err := askPause(ctx, socket, contract.RoutePause, root)
		if err != nil {
			if h.leavesGoing(ctx, socket, root, err) {
				return h.takeBack(ctx, made, err)
			}
			continue
		}
		reached = true
		if isNew {
			made.sockets = append(made.sockets, socket)
		}
	}
	if !reached {
		return here
	}
	releasePending()
	h.peersChanged(ctx)
	return nil
}

// orderRootLast moves rootSocket to the end of sockets so a peer holding root
// advertises Status.Paused only once every other peer has accepted the pause.
func orderRootLast(sockets []string, rootSocket string) []string {
	if rootSocket == "" {
		return sockets
	}
	idx := slices.Index(sockets, rootSocket)
	if idx < 0 || idx == len(sockets)-1 {
		return sockets
	}
	out := slices.Clone(sockets)
	copy(out[idx:], out[idx+1:])
	out[len(out)-1] = rootSocket
	return out
}

// takeBack ends what is new of a pause that failed with cause, and returns what
// its caller is told.
func (h *Harness) takeBack(ctx context.Context, made deskPause, cause error) error {
	if errors.Is(cause, errNoRoute) {
		cause = errOlderDaemon
	}
	// [LIVENESS] the caller may be gone, and what is paused would then wait for good.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pauseUndoTimeout)
	defer cancel()
	hereStays := h.takeBackHere(ctx, made)
	sockets := made.sockets
	if made.here.renewed {
		// [LIVENESS] the pause it took over was over everywhere, and this one kept its end from the other Daemons (leaveDesk).
		sockets = h.peersAtWork(ctx)
	}
	peerStays := h.takeBackPeers(ctx, made, sockets)
	h.peersChanged(ctx)
	if hereStays || peerStays {
		return partlyRun(cause)
	}
	return cause
}

func (h *Harness) takeBackHere(ctx context.Context, made deskPause) bool {
	if !made.here.isNew {
		return false
	}
	_, err := h.lift(ctx, personHold(made.root))
	return err != nil
}

func (h *Harness) takeBackPeers(ctx context.Context, made deskPause, sockets []string) bool {
	stays := false
	for _, socket := range sockets {
		_, err := askPause(ctx, socket, contract.RouteResume, made.root)
		holds := slices.Contains(made.sockets, socket) || h.runsUnder(ctx, socket, made.root)
		stays = stays || holds && !nothingGoes(err)
	}
	return stays
}

type peerResume struct {
	reached bool
	failed  error
}

// resumeDesk lifts a person's pause of root in this Daemon and the others. The
// Daemon that runs root is resumed first, then active peers are discovered
// afresh so no helper that woke before root lifted can escape resume; one
// failure does not keep the rest from going on.
func (h *Harness) resumeDesk(ctx context.Context, root string) error {
	defer h.pauses.desk.lock(root)()
	h.look(ctx)
	rootSocket := h.runElsewhere(root).socket
	var here error
	var peers peerResume
	if rootSocket != "" {
		peers = h.resumePeers(ctx, root, []string{rootSocket})
		rest := slices.DeleteFunc(h.peersAtWork(ctx), func(s string) bool { return s == rootSocket })
		peers.merge(h.resumePeers(ctx, root, rest))
		here = h.resumeHere(ctx, root)
	} else {
		here = h.resumeHere(ctx, root)
		peers = h.resumePeers(ctx, root, h.peersAtWork(ctx))
	}
	if peers.reached {
		h.peersChanged(ctx)
	}
	return finishResumeDesk(here, peers)
}

func (p *peerResume) merge(other peerResume) {
	p.reached = p.reached || other.reached
	if p.failed == nil {
		p.failed = other.failed
	}
}

func (h *Harness) resumePeers(ctx context.Context, root string, sockets []string) peerResume {
	var out peerResume
	for _, socket := range sockets {
		_, err := askPause(ctx, socket, contract.RouteResume, root)
		out.reached = out.reached || err == nil
		if out.failed == nil && !nothingGoes(err) && h.runsUnder(ctx, socket, root) {
			out.failed = err
		}
	}
	return out
}

func finishResumeDesk(here error, peers peerResume) error {
	failed := peers.failed
	if !nothingGoes(here) {
		failed = here
	}
	switch {
	case failed != nil && (peers.reached || here == nil):
		return partlyRun(failed)
	case failed != nil:
		return failed
	case peers.reached:
		return nil
	}
	return here
}

// leaveDesk lifts a person's pause of root that is over since root, which it held
// here, went idle: here, and what other Daemons hold of it.
// [LIMITATION] a Daemon that is killed tells the others nothing, so what they hold for its root stays paused until a resume.
func (h *Harness) leaveDesk(root string) {
	defer h.pauses.desk.lock(root)()
	if !h.liftClosing(personHold(root)) {
		return
	}
	for _, socket := range h.peersAtWork(h.ctx) {
		// [LIMITATION] a Daemon that does not answer keeps its part paused, and asking for the resume lifts it.
		_, _ = askPause(h.ctx, socket, contract.RouteResume, root)
	}
	h.peersChanged(h.ctx)
}

// peersAtWork looks now, and lists the sockets of the other Daemons that run a
// Session, sorted. One that runs none has nothing to pause or resume.
func (h *Harness) peersAtWork(ctx context.Context) []string {
	h.look(ctx)
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	var sockets []string
	for _, run := range h.peers.at {
		sockets = append(sockets, run.socket)
	}
	slices.Sort(sockets)
	return slices.Compact(sockets)
}

// peersChanged tells the Clients of what other Daemons paused or resumed.
func (h *Harness) peersChanged(ctx context.Context) {
	h.look(ctx)
	h.hub.send(contract.NoticeSessions)
}

// askPause sends the Daemon on socket RoutePause or RouteResume of root for its
// own part, and reports whether a pause is new there.
// [LIMITATION] an answer that takes longer than pauseAskTimeout counts as a failure although that Daemon may have paused its part, which then shows as paused until a resume.
func askPause(ctx context.Context, socket, route, root string) (isNew bool, err error) {
	// [FAILURE-CLASS] a Client that goes away does not cut the answer off, which says what is to be taken back.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pauseAskTimeout)
	defer cancel()
	header, err := exchange(ctx, socket, http.MethodPost, routeOf(route, root), nil)
	return header.Get(pauseNewHeader) != "", err
}

// leavesGoing reports whether err, the answer of the Daemon on socket to a pause
// of root, leaves a Run under root going there. A Daemon that is silent, broken or
// too old to have the route is no hindrance while it runs none.
func (h *Harness) leavesGoing(ctx context.Context, socket, root string, err error) bool {
	return (errors.Is(err, errNoRoute) || !nothingGoes(err)) && h.runsUnder(ctx, socket, root)
}

// runsUnder reports whether the Daemon on socket runs root or a helper under it,
// by the last look, or a Session that it cannot tell of.
func (h *Harness) runsUnder(ctx context.Context, socket, root string) bool {
	h.peers.mu.Lock()
	ids := slices.Collect(maps.Keys(runsOn(h.peers.at, socket)))
	h.peers.mu.Unlock()
	return slices.ContainsFunc(ids, func(id string) bool {
		line, err := h.lineage(ctx, id)
		return err != nil || slices.Contains(line, root)
	})
}

// nothingGoes reports whether err, the answer of one Daemon to a pause or a
// resume, says no more than that nothing of it is there to pause or resume. It
// holds for nil.
func nothingGoes(err error) bool {
	return err == nil || isNotFound(err) || isGone(err) ||
		models.IsCode(err, models.CodeInvalidState) || models.IsCode(err, host.CodeNotWriter)
}
