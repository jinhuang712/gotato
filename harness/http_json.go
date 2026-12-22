package harness

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// maxBody is the largest request body the Daemon's routes read.
const maxBody = 1 << 20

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

// writeError answers with err, with the status the runtime gives its code.
func writeError(w http.ResponseWriter, err error) {
	body := errorBody{Message: err.Error(), NotRun: models.NotRun(err), Retryable: models.Retryable(err)}
	status := httpapi.StatusFor(err)
	if runtimeErr, ok := errors.AsType[*models.RuntimeError](err); ok {
		body.Code = string(runtimeErr.Code)
		if own, ok := daemonStatus[body.Code]; ok {
			status = own
		}
		writeRetryAfter(w, runtimeErr)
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
	writeJSON(w, status, body)
}

func writeRetryAfter(w http.ResponseWriter, runtimeErr *models.RuntimeError) {
	if ms, err := strconv.ParseInt(runtimeErr.Details["retry_after_ms"], 10, 64); err == nil && ms > 0 {
		w.Header().Set("Retry-After", strconv.FormatInt(wholeSeconds(time.Duration(ms)*time.Millisecond), 10))
	}
}

func writeErrorHeaders(w http.ResponseWriter, err error, body *errorBody) {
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

// writeJSON answers with value as JSON.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// decode reads a request body into into; an empty body leaves it zero. It
// answers the request itself and reports false when the body is wrong.
func decode(w http.ResponseWriter, r *http.Request, into any) bool {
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
		writeDecodeError(w, err)
		return false
	}
	var trailing struct{}
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writeBodyTooLarge(w)
			return false
		}
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the request body has trailing data"))
		return false
	}
	return true
}

func writeDecodeError(w http.ResponseWriter, err error) {
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		writeBodyTooLarge(w)
		return
	}
	writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the request body is wrong: "+err.Error()))
}

func writeBodyTooLarge(w http.ResponseWriter) {
	writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{
		Code:    codeBodyTooLarge,
		Message: "harness: request body too large",
	})
}

func wholeSeconds(d time.Duration) int64 {
	seconds := int64(d / time.Second)
	if d%time.Second > 0 {
		seconds++
	}
	return seconds
}
