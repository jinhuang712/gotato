package harness

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
)

const (
	// forwardTimeout bounds a request sent to another Instance when
	// ForwardConfig gives no Client, and the wait for the header of its answer.
	forwardTimeout = 30 * time.Second
	// forwardIdleConns is how many idle connections are kept to each Instance.
	forwardIdleConns = 64
	// forwardIdleTimeout is how long an idle connection to an Instance is kept.
	forwardIdleTimeout = 90 * time.Second
)

// peerURL is the base URL of a request to another Daemon; its host is never
// resolved.
const peerURL = "http://daemon"

// peerSilent is the message of a request whose Session runs in another Daemon
// that took the request and gave no answer.
const peerSilent = "harness: the Daemon that runs this conversation does not answer"

// place is where a Session runs that does not run here: a Daemon of the desk,
// by its socket, or another Instance, by its address. The zero value is here.
type place struct {
	socket, address string
	client          *http.Client
}

// isHere reports whether p is this Daemon.
func (p place) isHere() bool { return p.socket == "" && p.address == "" }

// name is what a log calls the place.
func (p place) name() string { return cmp.Or(p.socket, p.address) }

// base is the URL that a path of the place follows.
func (p place) base() string {
	if p.socket != "" {
		return peerURL
	}
	return strings.TrimRight(p.address, "/")
}

// streaming is p with no bound on how long its answer takes.
func (p place) streaming() place {
	client := *p.client
	client.Timeout = 0
	p.client = &client
	return p
}

// peerPlace is the Daemon on socket. Its client keeps no connection, so it holds
// nothing of a Daemon that ends.
func peerPlace(socket string) place {
	return place{socket: socket, client: &http.Client{
		CheckRedirect: answerRedirect,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
		},
	}}
}

// newForwardClient returns the client that reaches the other Instances: a copy
// of what the program gave, or one of our own.
func newForwardClient(given *http.Client) *http.Client {
	client := &http.Client{}
	if given != nil {
		*client = *given
	} else {
		client.Transport = newForwardTransport()
	}
	client.Timeout = cmp.Or(client.Timeout, forwardTimeout)
	client.CheckRedirect = answerRedirect
	return client
}

func newForwardTransport() *http.Transport {
	transport := &http.Transport{}
	// The program may have put a RoundTripper of its own in place of the default.
	if standard, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = standard.Clone()
	}
	transport.MaxIdleConnsPerHost = forwardIdleConns
	transport.IdleConnTimeout = forwardIdleTimeout
	transport.ResponseHeaderTimeout = forwardTimeout
	return transport
}

// answerRedirect gives a redirect back as the answer, in place of following it.
func answerRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// sendOn sends the request to to, with a body of at most limit bytes, and returns
// the answer to pass on. It returns none with handled when it answered r itself,
// and none without when nobody listens there, with r as it was.
func sendOn(w http.ResponseWriter, r *http.Request, to place, limit int64) (answer *http.Response, handled bool) {
	body, ok := readForwardBody(w, r, limit)
	if !ok {
		return nil, true
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, to.base()+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		writeError(w, fmt.Errorf("harness: forward the request: %w", err))
		return nil, true
	}
	copyEndToEnd(request.Header, r.Header)
	request.Header.Del("Content-Length")
	request.Header.Set(httpapi.ForwardedHeader, "true")
	answer, err = to.client.Do(request)
	if isGone(err) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		return nil, false
	}
	if err != nil {
		// [FAILURE-CLASS] who took the request may have acted on it, so the answer does not say not_run.
		writeForwardFailed(w, err)
		return nil, true
	}
	if answer.StatusCode >= http.StatusMultipleChoices && answer.StatusCode < http.StatusBadRequest {
		// [SECURITY] nobody sends the request on to an address that Allow has not seen.
		_ = answer.Body.Close()
		writeForwardFailed(w, fmt.Errorf("peer %s answered redirect %d", to.name(), answer.StatusCode))
		return nil, true
	}
	return answer, true
}

// isForwarded reports whether another Daemon sent the request here.
func isForwarded(r *http.Request) bool { return r.Header.Get(httpapi.ForwardedHeader) != "" }

// isGone reports whether err says that nobody listens at a place, so nobody had
// the request. One that is slow to answer is not gone.
func isGone(err error) bool {
	dial, ok := errors.AsType[*net.OpError](err)
	return ok && dial.Op == "dial" && !dial.Timeout()
}

// readForwardBody reads the body of a request that goes elsewhere. It answers the
// request itself and reports false when the body is wrong.
func readForwardBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	if r.Body == nil || r.Method == http.MethodGet {
		return nil, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		writeBodyError(w, err)
		return nil, false
	}
	return body, true
}

func writeForwardFailed(w http.ResponseWriter, err error) {
	log.Printf("harness: 502 forward_failed: %v", err)
	writeJSON(w, http.StatusBadGateway, errorBody{Code: codeForwardFailed, Message: peerSilent})
}

// passOn answers with what another place answered: its end-to-end headers, its
// status and its body, a stream frame by frame.
func passOn(w http.ResponseWriter, answer *http.Response) {
	defer func() { _ = answer.Body.Close() }()
	copyEndToEnd(w.Header(), answer.Header)
	w.WriteHeader(answer.StatusCode)
	if isStream(answer.Header) {
		passFrames(w, answer.Body)
		return
	}
	_, _ = io.Copy(w, answer.Body)
}

// copyEndToEnd adds the end-to-end headers of src to dst, without the hop-by-hop
// ones and those that Connection names (RFC 9110, section 7.6.1).
func copyEndToEnd(dst, src http.Header) {
	skip := hopByHopHeaders(src)
	for name, values := range src {
		if skip[http.CanonicalHeaderKey(name)] {
			continue
		}
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}

func hopByHopHeaders(src http.Header) map[string]bool {
	skip := map[string]bool{
		"Connection": true, "Proxy-Connection": true, "Keep-Alive": true,
		"Proxy-Authenticate": true, "Proxy-Authorization": true,
		"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	}
	for _, value := range src.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			if name := strings.TrimSpace(token); name != "" {
				skip[http.CanonicalHeaderKey(name)] = true
			}
		}
	}
	return skip
}
