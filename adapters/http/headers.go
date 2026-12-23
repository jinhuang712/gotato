package http

// SessionIDHeader is the request header that names the Session a request is
// about. A load balancer hashes on it to send every request for a Session to
// one Instance, its writer. The handler reads it as a check: it must agree
// with the Session ID in the path or the body, or the request is refused with
// 400, since the load balancer would have routed it for another Session. A
// request that creates a Session answers with the new ID in a header of the
// same name, for the client to send next time.
const SessionIDHeader = "session-id"

// RecordEpochHeader carries the epoch of a Session's Record, which is another
// one when the Record was deleted and created again under the same ID. The
// Session's stream answers with it, and a client that resumes the stream sends
// it back, here or in the record_epoch parameter, which wins.
const RecordEpochHeader = "Record-Epoch"

// NotRunHeader marks an answer whose request did not run (models.NotRun), on
// any status: 503 for a draining or overloaded Instance, 409 for a busy
// Session, 404 for a Session that does not exist, 400 for a request refused
// before it ran. It says the request is safe to send again without running it
// twice; it does not say sending it again helps. Read it with RetryableHeader.
// The runtime decides it, never the status. Its value is "true", and the body
// says the same in "not_run".
const NotRunHeader = "Gotato-Not-Run"

// RetryableHeader marks an answer to a request that may succeed when sent
// again later (models.Retryable): a busy Session, a draining or overloaded
// Instance, a store failure. It is absent for a 400 or a 404, which fail the
// same everywhere. A request worth sending to another Instance is one marked
// both not run and retryable, except not_writer, whose retry goes to the
// WriterHeader address. Its value is "true", and the body says the same in
// "retryable".
const RetryableHeader = "Gotato-Retryable"

// WriterHeader carries, on a not_writer answer, the address the writer of the
// Run advertises. The body says the same in "writer". It is absent when the
// writer advertises none.
const WriterHeader = "Gotato-Writer"

// ForwardedHeader marks a request that another Instance forwarded here (see
// WithForwarding). Its value is "true". Such a request is never forwarded
// again.
const ForwardedHeader = "Gotato-Forwarded"
