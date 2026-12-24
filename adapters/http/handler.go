// Package http exposes a host.Runner over HTTP. It is a protocol adapter:
// every route maps onto one Runner method, and Agent and Session semantics stay
// in the runtime. A Handler is an http.Handler: pass it to http.ListenAndServe,
// or mount it with mux.Handle.
//
// It is a Go module of its own (github.com/jinhuang712/gotato/adapters/http), so
// the root module carries no transport. Its name is the one of net/http, which
// a program that serves it imports as well, so the program imports this one as
// httpapi:
//
//	import (
//		"net/http"
//
//		httpapi "github.com/jinhuang712/gotato/adapters/http"
//	)
//
//	_ = http.ListenAndServe(addr, httpapi.New(runner))
//
// # Routes
//
// Bodies are JSON and unknown fields are refused (400); a body over 1 MiB (see
// WithMaxBody) is refused (413). Errors are {"code", "message", "not_run"?,
// "retryable"?}, and every one of a route carries a code. A path with no route
// (404) and a method it does not take (405) get the plain text of net/http.
//
// # Telling a refusal apart
//
// An error answer sets two headers from the runtime's own answer, never
// from the status: Gotato-Not-Run: true when nothing happened (the request is
// safe to send again, here or elsewhere), and Gotato-Retryable: true when
// sending it again later may succeed. Not run does not mean worth resending: a
// 404 or a 400 is not run, and will fail the same on every Instance. A client
// or load balancer retries on another Instance only when both are set, and for
// not_writer it goes to the Gotato-Writer address instead. RUNBOOK.md has the
// table of every code with its status.
//
//	GET    /healthz                         liveness: 200 {ok, contract}
//	GET    /readyz                          readiness: 200, or 503 while draining or lapsed {ok, draining?, lapsed?, active_runs, active_sessions}
//	GET    /v1/agents                       200 {agents: [name], max_effect: {name: effect}}
//	GET    /v1/tasks                        200 {tasks: [{name, agent}]}: the registered TaskSpecs by name, each with the AgentProfile it runs
//	POST   /v1/sessions                     {agent? | task?, id?, metadata?} → 201 session summary; 409 if id exists;
//	                                        400 for a metadata key under "gotato.", for task with agent, or for a task that is not registered
//	GET    /v1/sessions?limit=N&cursor=C    → 200 {sessions: [listing columns], next?}; 400 not_supported when the store does not list
//	GET    /v1/sessions/{id}                → 200 session document
//	DELETE /v1/sessions/{id}                → 200 {id, deleted}
//	POST   /v1/sessions/{id}/fork           → 201 summary of the fork
//	GET    /v1/sessions/{id}/events?kind=   → 200 JSON Lines of the Session's stored Events
//	GET    /v1/sessions/{id}/context        → 200 context report (what the model would see now)
//	GET    /v1/sessions/{id}/stream?after=N&record_epoch=E
//	                                        → SSE: stream, event*, reconnect?   (resumes after N; Last-Event-ID too)
//	POST   /v1/sessions/{id}/compact        {keep_messages?, min_tokens?} → 200 compaction result
//	POST   /v1/sessions/{id}/runs           {prompt | continue, timeout_ms?, agent?} → 200 run result
//	POST   /v1/sessions/{id}/runs/stream    {prompt | continue, timeout_ms?, agent?} → SSE: event*, result | error, reconnect?
//	POST   /v1/sessions/{id}/messages       {kind?, text}                  → 202 queued for the Run in flight, or 200 the Run it started
//	POST   /v1/sessions/{id}/notices        {kind, text}                   → 202 {queued, number, message_id}: a notice for the model's next call
//	POST   /v1/sessions/{id}/abort          → 202 {session_id, status}: stop the Run in flight
//
// A Run request refused before the Run holds its Session (busy here or on
// another Instance, a Session that does not exist, an unknown Agent, a drain,
// capacity) answers the same on both run routes: the status and headers above,
// and no stream. The stream starts once the Run is starting; a failure after
// that arrives as an error event.
//
// A Session whose stored Agent is no longer registered answers 400
// (invalid_argument, "unknown agent", not run). The run body's "agent" repairs
// it: it rebinds the Session to a registered Agent, as host.RunRequest.Agent
// does. Who may choose the Agent is for your middleware to decide.
//
// # A Run lives as long as its request
//
// A client that drops POST /v1/sessions/{id}/messages (when it started a
// Run), POST .../runs or POST .../runs/stream ends the Run: it settles as
// canceled. A client cannot start a Run and walk away. A message (steer,
// follow_up or interrupt) with no Run going starts one, and its response is
// held until that Run settles (200 with the Run's result).
//
// GET /v1/sessions/{id}/stream is the other kind: it only watches. It may drop
// at any time and resume with Last-Event-ID (or after and record_epoch)
// without touching a Run. So a front end holds one POST open for the whole
// Run, and watches through a separate GET stream. A delta (text_delta and the
// like) is sent live and is not replayed on resume; the stored reply_ended
// Event holds the whole text, and a client replaces its partial text with it.
//
// An Event's JSON "number" is its position in the Session's Record, and the
// SSE "id" is the same number. A delta is not stored, so it has no id, and
// its "number" repeats that of the stored Event it follows: by design, it
// says where in the Record the delta falls.
//
// A client that takes longer than 30 seconds to read a frame of a stream is
// cut, so that one which stopped reading holds nothing here. One that watches a
// Session resumes after the last Event it read; one that holds the stream of a
// Run ends that Run, as any client that drops it does.
//
// A message (steer, follow_up or interrupt), a notice and an abort reach the
// Run in flight on this Instance. For a Run another live Instance writes, they
// answer 409 not_writer, marked not run, with the writer's advertised address
// in the Gotato-Writer header and the body's "writer". WithForwarding sends
// such a request to that address instead, once.
//
// Authentication, rate limiting, and logging belong to the embedding
// application: wrap the Handler with your own middleware. To stop a process,
// call Runner.Drain first, then http.Server.Shutdown, then Runner.Close (see
// host.Config).
package http

import (
	"net/http"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// The defaults that the Options change.
const (
	// defaultMaxBody is the largest JSON request body.
	defaultMaxBody = 1 << 20
	// defaultKeepAlive is how long a stream waits for an Event before it sends
	// a keep-alive comment.
	defaultKeepAlive = 15 * time.Second
)

// frameTimeout is how long a client may take to read one frame of a stream.
const frameTimeout = 30 * time.Second

// ContractVersion is the HTTP contract version. Field names and status codes
// documented here are stable within a version.
const ContractVersion = "2"

// Handler serves the API.
type Handler struct {
	runner    *host.Runner
	mux       *http.ServeMux
	keepAlive time.Duration
	// frameTimeout is the constant of its name, or the value a test set.
	frameTimeout time.Duration
	maxBody      int64
	// forwarding sends a request for a Run that another Instance writes to that
	// Instance. Nil answers it not_writer.
	forwarding *forwarding
}

// Option configures New.
type Option func(*Handler)

// WithMaxBody sets the largest JSON request body in bytes; a larger one is
// refused with 413. The default is 1 MiB. A value of zero or less keeps it.
func WithMaxBody(n int64) Option {
	return func(h *Handler) {
		if n > 0 {
			h.maxBody = n
		}
	}
}

// WithKeepAlive sets how long a stream of a Session or of a Run stays silent
// before it sends a comment line, so a proxy with an idle limit does not cut it.
// The default is 15 seconds. A value of zero or less keeps it.
func WithKeepAlive(d time.Duration) Option {
	return func(h *Handler) {
		if d > 0 {
			h.keepAlive = d
		}
	}
}

// WithForwarding turns on forwarding. A message, a notice or an abort that
// reaches this Instance while another live Instance writes the Run is sent, as
// it came, to the address that Instance advertises, with the header Gotato-Forwarded, and
// that answer is returned. A request that carries the header is never forwarded
// again: it is answered not_writer. A nil client uses one with a 30 second
// timeout, which also bounds a forwarded message that finds no Run and starts
// one: the Run is canceled with the request.
//
// The forwarded request carries the caller's headers, so your own
// authentication applies at the writer. The address is read from the Store, and
// anyone who can write that row can name it, so a forward goes only to an
// address for which allow returns true; any other is answered not_writer, as
// without forwarding. A nil allow forwards nowhere. Gotato connects to nothing
// else, so the client never follows a redirect: a writer that answers one has
// its answer relayed as it is. WithForwarding uses a copy of your client with
// that rule, and your client is not changed.
func WithForwarding(client *http.Client, allow func(address string) bool) Option {
	return func(h *Handler) {
		h.forwarding = newForwarding(client, allow)
	}
}

// New creates a Handler over runner.
func New(runner *host.Runner, options ...Option) *Handler {
	h := &Handler{runner: runner, mux: http.NewServeMux(), keepAlive: defaultKeepAlive, frameTimeout: frameTimeout, maxBody: defaultMaxBody}
	for _, option := range options {
		if option != nil {
			option(h)
		}
	}
	for pattern, serve := range map[string]route{
		"GET /healthz":      healthy,
		"GET /readyz":       h.ready,
		"GET /v1/agents":    h.agents,
		"GET /v1/tasks":     h.tasks,
		"POST /v1/sessions": h.createSession,
		"GET /v1/sessions":  h.listSessions,
	} {
		h.mux.Handle(pattern, serve)
	}
	const session = "/v1/sessions/{id}"
	for pattern, serve := range map[string]route{
		"GET " + session:                   h.getSession,
		"DELETE " + session:                h.deleteSession,
		"POST " + session + "/fork":        h.fork,
		"GET " + session + "/events":       h.events,
		"GET " + session + "/context":      h.contextReport,
		"GET " + session + "/stream":       h.sessionStream,
		"POST " + session + "/compact":     h.compact,
		"POST " + session + "/runs":        h.run,
		"POST " + session + "/runs/stream": h.runStream,
		"POST " + session + "/messages":    h.onWriter(h.message),
		"POST " + session + "/notices":     h.onWriter(h.notice),
		"POST " + session + "/abort":       h.onWriter(h.abortSession),
	} {
		h.mux.Handle(pattern, scoped(serve))
	}
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// scoped wraps a route with an {id}: the session-id header, when the request
// carries one, must name that Session.
func scoped(next route) route {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := checkSessionHeader(r, r.PathValue("id")); err != nil {
			return err
		}
		return next(w, r)
	}
}

// checkSessionHeader reports an error when the request's session-id header
// names another Session than id. An absent or blank header agrees with all.
func checkSessionHeader(r *http.Request, id string) error {
	header := strings.TrimSpace(r.Header.Get(SessionIDHeader))
	if header == "" || id == "" || header == id {
		return nil
	}
	return refusal(models.CodeInvalidArgument, "the %s header names session %q, the request is about session %q", SessionIDHeader, header, id)
}

// healthy answers the liveness probe: the process is up. It stays 200 while
// the Runner drains, so an orchestrator does not restart an Instance that is
// finishing its Runs.
func healthy(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "contract": ContractVersion})
	return nil
}

// readiness is the body of the readiness probe.
type readiness struct {
	OK             bool `json:"ok"`
	Draining       bool `json:"draining,omitempty"`
	Lapsed         bool `json:"lapsed,omitempty"`
	ActiveRuns     int  `json:"active_runs"`
	ActiveSessions int  `json:"active_sessions"`
}

// ready answers the readiness probe. It answers 503, so that the load balancer
// sends no new work to this Instance, while the Runner drains, and while its
// Liveness row is lapsed: such a Runner refuses writes until the store answers
// again and it registers a new one (Runner.Lapsed).
func (h *Handler) ready(w http.ResponseWriter, _ *http.Request) error {
	body := readiness{
		Draining: h.runner.Draining(), Lapsed: h.runner.Lapsed(),
		ActiveRuns: h.runner.ActiveRuns(), ActiveSessions: h.runner.ActiveSessions(),
	}
	body.OK = !body.Draining && !body.Lapsed
	status := http.StatusOK
	if !body.OK {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, body)
	return nil
}

// agents answers the names of the registered AgentProfiles and the MaxEffect of
// each that sets one. A profile that cannot be read now is listed without it,
// as tasks does.
func (h *Handler) agents(w http.ResponseWriter, r *http.Request) error {
	names := h.runner.AgentProfiles()
	maxEffects := map[string]models.ToolEffect{}
	for _, name := range names {
		if spec, err := h.runner.AgentProfile(r.Context(), name); err == nil && spec.MaxEffect != models.ToolEffectUnspecified {
			maxEffects[name] = spec.MaxEffect
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": names, "max_effect": maxEffects})
	return nil
}

// tasks answers the registered TaskSpecs, sorted by name, each with the
// AgentProfile it runs. A TaskSpec that cannot be read now is listed without its
// "agent" (host.Runner.Tasks).
func (h *Handler) tasks(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]any{"tasks": h.runner.Tasks(r.Context())})
	return nil
}
