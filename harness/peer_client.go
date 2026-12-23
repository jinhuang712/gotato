package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// askTimeout bounds how long another Daemon may take to answer a look.
const askTimeout = time.Second

// peerURL is the base URL of a request to another Daemon; its host is never
// resolved.
const peerURL = "http://daemon"

// peerLook is what a look found: the Sessions and the count of background tasks
// that run in the other Daemons, and whether there is any other and a younger one.
type peerLook struct {
	at           map[string]peerRun
	tasks        int
	any, younger bool
}

// askPeers asks each other Daemon what it runs. before is what the last look
// found.
func (h *Harness) askPeers(ctx context.Context, before map[string]peerRun) peerLook {
	found := peerLook{at: map[string]peerRun{}}
	for _, socket := range h.cfg.Peers() {
		status, err := statusOf(ctx, socket)
		switch {
		case err == nil && status.DataDir == h.cfg.DataDir:
			found.any = true
			found.younger = found.younger || !status.Draining && status.StartedAt.After(h.started)
			found.tasks += status.Leases.Tasks
			for _, session := range status.Running {
				found.at[session.ID] = peerRun{
					socket: socket, title: session.Title, pause: session.Pause,
					byPerson: slices.Contains(status.Paused, session.ID),
				}
			}
		case err != nil && !isGone(err):
			found.any = true
			// [LIVENESS] a Daemon that is slow once keeps its Sessions, so their streams do not move back and forth.
			maps.Copy(found.at, runsAt(before, socket))
		}
	}
	return found
}

// runsAt returns the part of at that runs in the Daemon on socket.
func runsAt(at map[string]peerRun, socket string) map[string]peerRun {
	out := maps.Clone(at)
	maps.DeleteFunc(out, func(_ string, run peerRun) bool { return run.socket != socket })
	return out
}

// routeOf fills the {id} of a route pattern with an escaped id.
func routeOf(pattern, id string) string {
	return strings.Replace(pattern, "{id}", url.PathEscape(id), 1)
}

// statusOf asks the Daemon on socket about itself.
func statusOf(ctx context.Context, socket string) (contract.Status, error) {
	var status contract.Status
	err := ask(ctx, socket, http.MethodGet, contract.RouteStatus, &status)
	return status, err
}

// ask sends the Daemon on socket a request that it answers for itself alone,
// and decodes its answer into out, when out is not nil.
func ask(ctx context.Context, socket, method, path string, out any) error {
	// [LIVENESS] a Daemon that does not answer holds a look for askTimeout at most; a Client that goes away does not make it look gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askTimeout)
	defer cancel()
	_, err := exchange(ctx, socket, method, path, out)
	return err
}

// exchange is ask for as long as ctx lets it, and returns the header of the
// answer too.
func exchange(ctx context.Context, socket, method, path string, out any) (http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, method, peerURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("harness: ask the Daemon on %s: %w", socket, err)
	}
	request.Header.Set(httpapi.ForwardedHeader, "true")
	response, err := peerClient(socket).Do(request)
	if err != nil {
		return nil, fmt.Errorf("harness: ask the Daemon on %s: %w", socket, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode/100 != 2 {
		return nil, peerError(socket, response)
	}
	if out == nil {
		return response.Header, nil
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return nil, fmt.Errorf("harness: read the answer of the Daemon on %s: %w", socket, err)
	}
	return response.Header, nil
}

// peerError is the error that the Daemon on socket answered, with its code when
// it gave one. It is errNoRoute from an older one that has no such route.
func peerError(socket string, response *http.Response) error {
	var body errorBody
	if json.NewDecoder(io.LimitReader(response.Body, maxBody)).Decode(&body) != nil || body.Code == "" {
		return fmt.Errorf("harness: the Daemon on %s answered %s", socket, response.Status)
	}
	if body.Message == errNoRoute.Error() {
		return fmt.Errorf("harness: the Daemon on %s answered: %w", socket, errNoRoute)
	}
	err := models.ErrorOf(models.ErrorCode(body.Code), body.Message)
	err.NotRun, err.Retryable = body.NotRun, body.Retryable
	return fmt.Errorf("harness: the Daemon on %s answered: %w", socket, err)
}

// forward sends the request to the Daemon on socket and passes its answer on
// as it arrives. It reports false, with the request as it was, when that
// Daemon is gone, so that the request is served here.
func forward(w http.ResponseWriter, r *http.Request, socket string) bool {
	response, handled := dialPeer(w, r, socket)
	if !handled {
		return false
	}
	if response != nil {
		defer func() { _ = response.Body.Close() }()
		relayResponse(w, response)
	}
	return true
}

func dialPeer(w http.ResponseWriter, r *http.Request, socket string) (*http.Response, bool) {
	body, ok := readForwardBody(w, r)
	if !ok {
		return nil, true
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, peerURL+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		writeError(w, fmt.Errorf("harness: forward the request: %w", err))
		return nil, true
	}
	copyEndToEnd(request.Header, r.Header)
	request.Header.Del("Content-Length")
	request.Header.Set(httpapi.ForwardedHeader, "true")
	response, err := peerClient(socket).Do(request)
	if isGone(err) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		return nil, false
	}
	if err != nil {
		// [FAILURE-CLASS] the other Daemon may have acted on the request, so it is not marked not run.
		writeForwardFailed(w, err)
		return nil, true
	}
	if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
		_ = response.Body.Close()
		writeForwardFailed(w, fmt.Errorf("peer %s answered redirect %d", socket, response.StatusCode))
		return nil, true
	}
	return response, true
}

// peerClient returns an HTTP client of the Daemon on socket. It keeps no
// connection, so it holds nothing of a Daemon that ends.
func peerClient(socket string) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
		},
	}
}

// isGone reports whether err says that no Daemon listens on a socket, so it
// had no request. A Daemon that is slow to answer is not gone.
func isGone(err error) bool {
	dial, ok := errors.AsType[*net.OpError](err)
	return ok && dial.Op == "dial" && !dial.Timeout()
}
