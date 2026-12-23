package harness

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

const (
	// maxBody is the largest request body the Daemon's routes read.
	maxBody = 1 << 20
	// maxMessageBody is the largest body of a request that carries a message,
	// whose files are in base64.
	maxMessageBody = 64 << 20
)

const (
	// codeBodyTooLarge is the code of a 413, as adapters/http writes it.
	codeBodyTooLarge = "body_too_large"
	// codeForwardFailed is the code of a 502 for a request that was sent on, as
	// adapters/http writes it.
	codeForwardFailed = "forward_failed"
)

// errorBody is the body of an error answer, as the runtime's contract
// writes it.
type errorBody struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message"`
	NotRun    bool   `json:"not_run,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
	Writer    string `json:"writer,omitempty"`
}

// daemonStatus is the status of an error whose code the runtime does not have.
var daemonStatus = map[string]int{
	contract.CodeNoKey:             http.StatusBadRequest,
	contract.CodeOutputGone:        http.StatusGone,
	contract.CodeOutputUnavailable: http.StatusNotImplemented,
}

// WriteError answers with err: the status the runtime gives its code, and no
// detail of a 5xx. The routes of the MCP servers answer with it too.
func WriteError(w http.ResponseWriter, err error) {
	body := errorBody{Message: err.Error(), NotRun: models.NotRun(err), Retryable: models.Retryable(err)}
	status := httpapi.StatusFor(err)
	if runtimeErr, ok := errors.AsType[*models.RuntimeError](err); ok {
		body.Code = string(runtimeErr.Code)
		if own, ok := daemonStatus[body.Code]; ok {
			status = own
		}
	}
	if isNotFound(err) {
		status, body.Code = http.StatusNotFound, string(models.CodeNotFound)
	}
	writeErrorHeaders(w, err, &body)
	// [SECURITY] a 5xx keeps store and file details in the log, out of the answer.
	if status >= http.StatusInternalServerError && !body.NotRun {
		log.Printf("harness: %d: %v", status, err)
		body.Message = http.StatusText(status)
	}
	WriteJSON(w, status, body)
}

func writeErrorHeaders(w http.ResponseWriter, err error, body *errorBody) {
	if wait, ok := host.RetryAfterOf(err); ok {
		// Retry-After counts whole seconds, rounded up so that it never names
		// a time before the Session is free.
		w.Header().Set("Retry-After", strconv.FormatInt(int64(math.Ceil(wait.Seconds())), 10))
	}
	if writer, ok := host.WriterOf(err); ok && writer != "" {
		body.Writer = writer
		w.Header().Set(httpapi.WriterHeader, writer)
	}
	if body.NotRun {
		w.Header().Set(httpapi.NotRunHeader, "true")
	}
	if body.Retryable {
		w.Header().Set(httpapi.RetryableHeader, "true")
	}
}

// WriteJSON answers with value as JSON. The routes of the MCP servers answer with
// it too.
func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// queryFlag reports whether the query of the request sets name, which only "true"
// does.
func queryFlag(r *http.Request, name string) bool { return r.URL.Query().Get(name) == "true" }

// DecodeJSON reads the body of a request into into, at most 1 MiB of it, with no
// unknown field and nothing after the value. An empty body leaves into zero. It
// answers the request itself and reports false when the body is wrong. The routes
// of the MCP servers read their bodies with it too.
func DecodeJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	return decodeUpTo(w, r, maxBody, into)
}

// decodeMessage decodes a body that holds a message and its files.
func decodeMessage(w http.ResponseWriter, r *http.Request, into any) bool {
	return decodeUpTo(w, r, maxMessageBody, into)
}

// decodeUpTo decodes a body of at most limit bytes into into, and answers the
// request when it cannot.
func decodeUpTo(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(into)
	if errors.Is(err, io.EOF) {
		return true
	}
	if err != nil {
		writeBodyError(w, err)
		return false
	}
	// [CONTRACT] a second value in the body would be dropped in silence.
	var trailing struct{}
	err = decoder.Decode(&trailing)
	if errors.Is(err, io.EOF) {
		return true
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); !tooLarge {
		err = errTrailingData
	}
	writeBodyError(w, err)
	return false
}

// writeBodyError answers a request whose body could not be read, for err.
func writeBodyError(w http.ResponseWriter, err error) {
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		WriteJSON(w, http.StatusRequestEntityTooLarge, errorBody{
			Code:    codeBodyTooLarge,
			Message: "harness: request body too large",
		})
		return
	}
	if !errors.Is(err, errTrailingData) {
		err = models.ErrorOf(models.CodeInvalidArgument, "harness: the request body is wrong: "+err.Error())
	}
	WriteError(w, err)
}
