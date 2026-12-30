package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// This file deletes a helper that another Instance has. It is sent only where a
// Client's request for the helper would be: to the other Daemons of the desk, and
// to an address that ForwardConfig.Allow lets through.

// helperEndPoll is how often a helper that was stopped elsewhere is looked at until
// its Run ended.
const helperEndPoll = 50 * time.Millisecond

// helperPlace is where the helper id has to be deleted: here, unless another live
// Instance holds it. It fails with not_writer when nothing may be sent to that one,
// and with store_failure when the store does not tell whether there is one.
func (h *Harness) helperPlace(ctx context.Context, id string, look *instanceLook) (place, error) {
	if h.isAdmitted(id) {
		return place{}, nil
	}
	if run := h.runElsewhere(id); run.socket != "" {
		return peerPlace(run.socket), nil
	}
	writer, held, err := h.writerIn(ctx, id, look)
	switch {
	case err != nil:
		return place{}, unknown(ctx, "who writes a helper of the session", err)
	case !held:
		return place{}, nil
	case !h.canForward(writer.address):
		return place{}, notWriter(writer.address, "another instance runs a helper of this session")
	}
	return h.writerPlace(writer.address), nil
}

// deleteElsewhere has the Instance that holds the helper id of the deleted Session
// parent stop and delete it. It reports whether the helper was deleted.
func (h *Harness) deleteElsewhere(ctx context.Context, from http.Header, parent, id string) (bool, error) {
	// [OWNERSHIP] another Daemon may have begun to run it since the last look, and only a look tells its socket.
	h.lookFresh(ctx)
	to, err := h.helperPlace(ctx, id, h.newInstanceLook())
	if err != nil {
		return false, err
	}
	// [OWNERSHIP] the previous writer may have detached it during the lookup.
	if still, err := h.isStillHelperOf(ctx, parent, id); err != nil || !still {
		return false, err
	}
	if to.isHere() {
		// It was let go meanwhile.
		err = h.runner.DeleteSession(ctx, id)
		return err == nil, err
	}
	if err := askFor(ctx, to, http.MethodPost, routeOf(contract.RuntimeRouteAbort, id), from); err != nil && !isEnding(err) {
		// [DATA-LOSS] it may go on there, and is not deleted at work.
		return false, fmt.Errorf("harness: stop a helper: %w", err)
	}
	if err := h.awaitRest(ctx, id); err != nil {
		return false, err
	}
	if still, err := h.isStillHelperOf(ctx, parent, id); err != nil || !still {
		return false, err
	}
	// [DATA-LOSS] asked once: an answer that is lost may hide that it was done, and somebody may have made the ID anew since.
	err = askFor(ctx, to, http.MethodDelete, routeOf(contract.RuntimeRouteSession, id), from)
	return err == nil, err
}

// isEnding reports whether the refusal err of a stop leaves no Run that goes on:
// there was none, or it was ended and the store did not take the stop.
func isEnding(err error) bool {
	typed, ok := errors.AsType[*models.RuntimeError](err)
	return ok && (typed.Code == models.CodeInvalidState || typed.Code == models.CodeStoreFailure && !typed.NotRun)
}

// awaitRest returns once the store shows that nobody has the Session at work, or
// with the error of ctx.
func (h *Harness) awaitRest(ctx context.Context, id string) error {
	for {
		rec, err := h.openRecord(ctx, id)
		if err != nil {
			return err
		}
		if _, busy := rec.Holder(); !busy {
			return nil
		}
		if err := sleep(ctx, helperEndPoll); err != nil {
			return err
		}
	}
}

// askFor sends a request with no body for whoever sent the header from, and fails
// unless the answer says that it was done.
func askFor(ctx context.Context, to place, method, path string, from http.Header) error {
	request, err := http.NewRequestWithContext(ctx, method, to.base()+path, http.NoBody)
	if err != nil {
		return fmt.Errorf("harness: ask %s for a helper: %w", to.name(), err)
	}
	copyEndToEnd(request.Header, from)
	request.Header.Del("Content-Length")
	// [CONTRACT] the header names the Session that the Client deleted, and a request for another one is refused with it.
	request.Header.Del(httpapi.SessionIDHeader)
	request.Header.Set(httpapi.ForwardedHeader, "true")
	answer, err := to.client.Do(request)
	if err != nil {
		return fmt.Errorf("harness: ask %s for a helper: %w", to.name(), err)
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode/100 != 2 {
		return peerError(to.name(), answer)
	}
	return nil
}
