package wire

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// Error is a provider's refusal or a failed request. StatusCode is the HTTP
// status, or 0 when the failure was not one (a transport error, an error body
// sent with a 2xx status, a stream cut off). Message is the provider's own text
// where it sent one.
type Error struct {
	StatusCode int
	retryable  bool
	Message    string
	// cause is the error under a transport failure, kept for errors.Is and
	// errors.As; Message is the text callers show.
	cause error
	// Overflow is set when the request was refused for being longer than the
	// model's context window, as the Classifier says (DefaultClassifier: a 400
	// or 413 that says so, or an error event that does).
	Overflow bool
	// limit is the Verdict's Limit.
	limit int
}

// newError is the Error a Failure becomes under the Classifier's Verdict.
func newError(failure Failure, verdict Verdict) *Error {
	return &Error{StatusCode: failure.Status, retryable: verdict.Retryable, Message: errorText(planMessage(failure)), cause: failure.Err, Overflow: verdict.Overflow, limit: verdict.Limit}
}

// errorText is as much of a provider's text as an Error keeps. The cut may fall
// inside a character, whose bytes are then dropped.
func errorText(text string) string {
	return strings.ToValidUTF8(text[:min(len(text), maxErrorMessageBytes)], "")
}

// ContextOverflow reports whether the request was refused for being too long.
// The runtime reads it by this method, so it imports nothing from here, and
// ends the Run with the code context_overflow instead of model_failure.
func (e *Error) ContextOverflow() bool { return e != nil && e.Overflow }

// ContextLimit returns the limit, in tokens, that a refusal as too long names
// (the Verdict's Limit), such as the "200000" of "prompt is too long: 210000
// tokens > 200000 maximum", or 0 when it names none. Compaction reads it, by
// this method, to size its merge of the oldest Segments.
func (e *Error) ContextLimit() int {
	if e == nil || !e.Overflow {
		return 0
	}
	return e.limit
}

// Retryable reports whether the same request may succeed when sent again
// (a rate limit, an overload, a broken stream). The runtime reads it by this
// method, and sets Retryable on the Run's model_failure.
func (e *Error) Retryable() bool { return e != nil && e.retryable }

// Unwrap returns the transport error under this one, or nil.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Public returns the error's text for the Model, Events and clients. A Message
// is the provider's own reply (cut on a rune boundary) or a fixed text of this
// package; the transport error that may name a host stays on Unwrap. So a
// caller sees why a provider refused ("model not found"), never where the
// request went.
//
// [SECURITY] the transport cause that may name a host stays on Unwrap and is never public.
func (e *Error) Public() string { return e.Error() }

// Error implements the error interface: "model: HTTP 429: message", or
// without the status when there was none.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.StatusCode == 0 {
		return "model: " + e.Message
	}
	return fmt.Sprintf("model: HTTP %d: %s", e.StatusCode, e.Message)
}

// The limits of what a provider says of an error: the bytes read of a refusal's
// body, and the bytes of a text kept as the Message, wherever it was told. The
// Classifier sees the text before that cut.
//
// [LIVENESS] an error is read and kept in part only, however much of it a provider sends.
const (
	maxErrorBodyBytes    = 64 << 10
	maxErrorMessageBytes = 512
)

// providerError is how a provider writes what went wrong, in the body of a
// refusal or in the middle of a stream. OpenAI and Anthropic name the kind of
// the error in type, and Google in status.
type providerError struct {
	Message string          `json:"message"`
	Code    json.RawMessage `json:"code"`
	Type    string          `json:"type"`
	Status  string          `json:"status"`
}

// UnmarshalJSON reads an error that is an object, or its text alone, as some
// chat servers write it.
func (e *providerError) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &e.Message) == nil {
		return nil
	}
	type object providerError
	return json.Unmarshal(data, (*object)(e))
}

// failure is the Failure of a refused request, with the provider's own text,
// which may be empty.
func (e providerError) failure() Failure {
	return Failure{Message: e.Message, Code: errorCode(e.Code), Type: cmp.Or(e.Type, e.Status)}
}

// during is the Failure of an error told in the middle of a stream. Its text
// says what failed, and why as well as the provider said it.
func (e providerError) during(what string) Failure {
	failure := e.failure()
	failure.Message = what + ": " + cmp.Or(failure.Message, failure.Type, failure.Code, "no reason given")
	return failure
}

// refusalOf is the Failure a refusal's body tells: an object with an error in
// it, or a list whose first item is one. It is empty for any other body.
func refusalOf(data []byte) Failure {
	type body struct {
		Error providerError `json:"error"`
	}
	var list []body
	if json.Unmarshal(data, &list) == nil && len(list) > 0 {
		return list[0].Error.failure()
	}
	var item body
	if json.Unmarshal(data, &item) != nil {
		return Failure{}
	}
	return item.Error.failure()
}

// readErrorBody is the Failure a refusal's body tells, with the body as its text
// when the body names none.
func readErrorBody(body io.Reader) Failure {
	// A body that cannot be read to its end still says what arrived.
	data, _ := io.ReadAll(io.LimitReader(body, maxErrorBodyBytes))
	if len(data) == 0 {
		return Failure{Message: "empty response"}
	}
	refusal := refusalOf(data)
	if refusal.Message == "" {
		refusal.Message = string(bytes.TrimSpace(data))
	}
	return refusal
}

// errorCode reads an error's code, which providers write as a string, as a
// number or as null.
func errorCode(raw json.RawMessage) string {
	var code string
	if json.Unmarshal(raw, &code) == nil {
		return code
	}
	return string(raw)
}

// transportMessage is the public Message of a request that could not be sent.
//
// [SECURITY] a fixed text, so the transport error that names a host never reaches the Model or a client.
const transportMessage = "the request could not be sent"

// redirectMessage is the public Message of a redirect that was not followed.
//
// [SECURITY] a fixed text, so the address and the page of a redirect never reach the Model or a client.
const redirectMessage = "the endpoint redirects to another address, which is not followed; set the address the model answers at"

// streamInterruptedMessage is the public Message of a stream cut off.
//
// [SECURITY] a fixed text, so the read error that may name a host never reaches the Model or a client.
const streamInterruptedMessage = "stream interrupted"

// protocolFailure is the error of a reply that breaks the wire API's rules:
// the runtime ends the Run with the code model_protocol_failure.
func protocolFailure(format string, args ...any) *models.RuntimeError {
	return &models.RuntimeError{Code: models.CodeModelProtocolFailure, Operation: "ModelStream", Message: "model: " + fmt.Sprintf(format, args...)}
}

// refused is the error of a request that no provider can be sent: the runtime
// ends the Run with the code invalid_argument, and nothing is sent again.
func refused(format string, args ...any) *models.RuntimeError {
	return &models.RuntimeError{Code: models.CodeInvalidArgument, Operation: "Model.Stream", Message: "model: " + fmt.Sprintf(format, args...)}
}
