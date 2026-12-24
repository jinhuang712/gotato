package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// maxMessageBody is the largest body of a request that carries a message, whose
// files are in base64. Any other holds at most contract.MaxBodyBytes.
const maxMessageBody = 64 << 20

const (
	// codeBodyTooLarge is the code of a 413, as adapters/http writes it.
	codeBodyTooLarge models.ErrorCode = "body_too_large"
	// codeForwardFailed is the code of a 502 for a request that was sent on, as
	// adapters/http writes it.
	codeForwardFailed models.ErrorCode = "forward_failed"
)

// daemonStatus is the status of an error whose code the runtime does not have.
var daemonStatus = map[models.ErrorCode]int{
	contract.CodeNoKey:             http.StatusBadRequest,
	contract.CodeNoRoute:           http.StatusNotFound,
	contract.CodeOutputGone:        http.StatusGone,
	contract.CodeOutputUnavailable: http.StatusNotImplemented,
}

// WriteError answers with err as the runtime's routes do (httpapi.WriteError).
// The routes of the MCP servers answer with it too.
func WriteError(w http.ResponseWriter, err error) { httpapi.WriteError(w, err, daemonStatus) }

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
	return decodeUpTo(w, r, contract.MaxBodyBytes, into)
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
// Nothing of it was done.
func writeBodyError(w http.ResponseWriter, err error) {
	if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
		err = models.ErrorOf(codeBodyTooLarge, fmt.Sprintf("the request body is larger than %d bytes", tooLarge.Limit))
	} else if !errors.Is(err, errTrailingData) {
		err = models.ErrorOf(models.CodeInvalidArgument, "the request body is wrong: "+err.Error())
	}
	WriteError(w, notRun(err))
}
