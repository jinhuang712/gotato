package http

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/store"
)

// route serves one request. It returns an error instead of answering it, so
// that every failure is answered in one place and in one form. A route that has
// begun its answer returns nil.
type route func(w http.ResponseWriter, r *http.Request) error

// ServeHTTP implements http.Handler: it runs the route and answers the error it
// returns.
func (serve route) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := serve(w, r); err != nil {
		WriteError(w, err, nil)
	}
}

// WriteError answers a request with err as every route of this package does:
// the status of its code, the headers that a client or a load balancer acts on,
// and a body that says the same with a message to read. own is the status of
// each code that a service has beside the runtime's, for the routes it adds.
func WriteError(w http.ResponseWriter, err error, own map[models.ErrorCode]int) {
	failureOf(err, own).answer(w)
}

// errorResponse is the JSON body of every error answer.
type errorResponse struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	// NotRun says the request did not run, so it can be sent again, also to
	// another Instance.
	NotRun bool `json:"not_run,omitempty"`
	// Retryable says the same request, sent again later, may succeed.
	Retryable bool `json:"retryable,omitempty"`
	// RecordEpoch is the Record's current epoch, on a refusal to resume a
	// stream, for the client to start over with.
	RecordEpoch string `json:"record_epoch,omitempty"`
	// Writer is, on not_writer, the address the Run's writer advertises.
	Writer string `json:"writer,omitempty"`
}

// failure is all that a client is told of an error, decided once: an answer
// sends it whole, and a stream that has begun sends its body as a frame.
type failure struct {
	status int
	// retryAfter is how long the client should wait, 0 when the error names no
	// time.
	retryAfter time.Duration
	body       errorResponse
}

// failureOf turns any error into what the client is told of it, with the status
// of the codes in own.
func failureOf(err error, own map[models.ErrorCode]int) failure {
	status, message := toldOf(err, own)
	f := failure{status: status, body: errorResponse{
		Message: message,
		// [CONTRACT] a Run whose result was not kept did run, so nobody may send it again as if it had not.
		NotRun:    models.NotRun(err) && !errors.Is(err, host.ErrNotPersisted),
		Retryable: models.Retryable(err),
	}}
	if runtimeErr, ok := errors.AsType[*models.RuntimeError](err); ok {
		f.body.Code = string(runtimeErr.Code)
		f.body.RecordEpoch = runtimeErr.Details["record_epoch"]
	}
	f.body.Writer, _ = host.WriterOf(err)
	f.retryAfter, _ = host.RetryAfterOf(err)
	return f
}

// toldOf returns the status of err and the message a client reads. A message
// that is not the error's own text leaves that text in the server's log.
func toldOf(err error, own map[models.ErrorCode]int) (status int, message string) {
	switch {
	case errors.Is(err, host.ErrNotPersisted) && errors.Is(err, store.ErrConflict):
		status, message = http.StatusConflict, "another writer took the Session during the Run, so its result was not kept"
	case errors.Is(err, host.ErrNotPersisted):
		// A store_failure is a 503 elsewhere, which a balancer may answer by
		// sending the request to another Instance, and this Run did run.
		status, message = http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)
	default:
		status, message = statusOf(err, own), messageOf(err)
		if message != "" && (status < http.StatusInternalServerError || models.NotRun(err)) {
			return status, message
		}
		message = http.StatusText(status)
	}
	// [SECURITY] the details of a store or a file system go to the server's log and never to a client.
	log.Printf("adapter/http: %d %s: %v", status, http.StatusText(status), err)
	return status, message
}

// messageOf is what a client reads of err: the Message of its RuntimeError, and
// what stands behind it in a refusal, such as the name that is unknown. What a
// wrap put in front says where the error came through, which is for the log. It
// is empty for an error with no code.
func messageOf(err error) string {
	coded, ok := errors.AsType[*models.RuntimeError](err)
	if !ok {
		return ""
	}
	_, rest, _ := strings.Cut(err.Error(), coded.Error())
	return coded.Message + rest
}

// answer sends the failure. The headers a client or a load balancer acts on are
// written from the body, so the two cannot disagree.
func (f failure) answer(w http.ResponseWriter) {
	header := w.Header()
	if f.body.NotRun {
		header.Set(NotRunHeader, "true")
	}
	if f.body.Retryable {
		header.Set(RetryableHeader, "true")
	}
	if f.body.Writer != "" {
		header.Set(WriterHeader, f.body.Writer)
	}
	if f.retryAfter > 0 {
		// Retry-After counts whole seconds, rounded up so that it never names a
		// time before the Session is free.
		header.Set("Retry-After", strconv.FormatInt(int64(math.Ceil(f.retryAfter.Seconds())), 10))
	}
	writeJSON(w, f.status, f.body)
}

// writeJSON answers with value as JSON.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	// The status is sent, so a client that went away can be told nothing more.
	_ = enc.Encode(value)
}
