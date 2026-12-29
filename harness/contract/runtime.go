package contract

// The routes of the runtime's HTTP contract that the Daemon serves, because
// a Client calls them. Every other route of the runtime's handler answers 404
// through the Daemon.
const (
	// RuntimeRouteHealth answers GET with {"ok": true} while the Daemon runs.
	RuntimeRouteHealth = "/healthz"
	// RuntimeRouteReady answers GET with 200 when ready and 503 while draining.
	RuntimeRouteReady = "/readyz"
	// RuntimeRouteSession answers DELETE by deleting the Session {id} and its
	// Record.
	RuntimeRouteSession = "/v1/sessions/{id}"
	// RuntimeRouteAbort answers POST by stopping the Run of the Session {id}.
	// An optional QueryRunID query parameter restricts the stop atomically to
	// that Run ID and fails with not_found/no_run if another Run is active.
	RuntimeRouteAbort = "/v1/sessions/{id}/abort"
	// QueryRunID names the optional expected Run ID on RuntimeRouteAbort.
	QueryRunID = "run_id"
	// RuntimeRouteCompact answers POST by compacting the history of the
	// Session {id} now.
	RuntimeRouteCompact = "/v1/sessions/{id}/compact"
	// RuntimeRouteContext answers GET with the Report of what the model would
	// receive on the next Turn of the Session {id}.
	RuntimeRouteContext = "/v1/sessions/{id}/context"
	// RuntimeRouteStream answers GET with the server-sent stream of the
	// Events of the Session {id}.
	RuntimeRouteStream = "/v1/sessions/{id}/stream"
)

// The words of the runtime's HTTP contract that a Client reads. They stand here
// because a Client imports no runtime host.
const (
	// RuntimeCodeCannotResume is the code of a stream that cannot go on from
	// the position asked for, because the Record was replaced.
	RuntimeCodeCannotResume = "cannot_resume"
	// RuntimeCodeDraining is the code of a request that a Daemon refuses
	// because it ends. Nothing came of the request, and another Daemon may take
	// it.
	RuntimeCodeDraining = "draining"
	// RuntimeHeaderWriter is the header that carries, on a not_writer answer,
	// the address of the Daemon that writes the Session.
	RuntimeHeaderWriter = "Gotato-Writer"
	// RuntimeHeaderEpoch is the header that carries the epoch of the Record a
	// stream reads.
	RuntimeHeaderEpoch = "Record-Epoch"
)

// The frames of a Session's stream that carry no Event.
const (
	// RuntimeFrameStream opens a stream with the epoch of its Record.
	RuntimeFrameStream = "stream"
	// RuntimeFrameError ends a stream with the error JSON.
	RuntimeFrameError = "error"
	// RuntimeFrameReconnect ends a stream that goes on when it is opened again.
	RuntimeFrameReconnect = "reconnect"
)

// WhyMoved is the why of the reconnect frame that ends a Session's stream
// because the Session started or ended a Run in another Daemon. The Daemon
// that ended the stream knows where it goes on, so a Client opens it there
// again at once, after the last Event it has.
const WhyMoved = "moved"

// RuntimeWhyDraining is the why of the reconnect frame that ends a Session's
// stream because the Daemon that serves it ends.
const RuntimeWhyDraining = "draining"
