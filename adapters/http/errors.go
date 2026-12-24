package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// The codes of the failures that only the HTTP layer has. They stand beside the
// runtime's codes and replace none.
const (
	// codeBodyTooLarge is the code of a body over the cap.
	codeBodyTooLarge models.ErrorCode = "body_too_large"
	// codeForwardFailed is the code of a forward to the writer that failed.
	codeForwardFailed models.ErrorCode = "forward_failed"
)

// statusOfOwnCode is the HTTP status of each code of this package. It is apart
// from statusOfCode, which a test holds to the codes the runtime lists.
var statusOfOwnCode = map[models.ErrorCode]int{
	codeBodyTooLarge:  http.StatusRequestEntityTooLarge,
	codeForwardFailed: http.StatusBadGateway,
}

// statusOfCode is the HTTP status of each ErrorCode. Every code is listed, so
// a new one cannot be left to a default by accident; the test over
// models.ErrorCodes fails when one is missing.
var statusOfCode = map[models.ErrorCode]int{
	models.CodeInvalidArgument:  http.StatusBadRequest,
	models.CodeNotSupported:     http.StatusBadRequest,
	models.CodeNotFound:         http.StatusNotFound,
	models.CodeSessionClosed:    http.StatusConflict,
	models.CodeSessionClosing:   http.StatusConflict,
	models.CodeInvalidState:     http.StatusConflict,
	models.CodeBusy:             http.StatusConflict,
	models.CodeConflict:         http.StatusConflict,
	host.CodeCannotResume:       http.StatusConflict,
	host.CodeNotWriter:          http.StatusConflict,
	host.CodeAlreadyExists:      http.StatusConflict,
	models.CodeStoreFailure:     http.StatusServiceUnavailable,
	host.CodeOverloaded:         http.StatusServiceUnavailable,
	host.CodeDraining:           http.StatusServiceUnavailable,
	models.CodeLimitExceeded:    http.StatusTooManyRequests,
	models.CodeContextOverflow:  http.StatusUnprocessableEntity,
	models.CodeDeadlineExceeded: http.StatusGatewayTimeout,
	// A Run that was aborted answers 200 with its canceled result; canceled
	// reaches a status only when the caller left before anything ran, so the
	// status is seen in the server's log, not by a client.
	models.CodeCanceled:              http.StatusRequestTimeout,
	models.CodeModelFailure:          http.StatusInternalServerError,
	models.CodeModelProtocolFailure:  http.StatusInternalServerError,
	models.CodeToolResolutionFailure: http.StatusInternalServerError,
	models.CodeToolArgumentFailure:   http.StatusInternalServerError,
	models.CodeToolExecutionFailure:  http.StatusInternalServerError,
	models.CodeExtensionFailure:      http.StatusInternalServerError,
	models.CodeInternalInvariant:     http.StatusInternalServerError,
}

// StatusFor maps a runtime error to an HTTP status. It translates the error's
// code; it decides nothing about whether the request ran or may be retried,
// which the error says itself.
func StatusFor(err error) int { return statusOf(err, nil) }

// statusOf is StatusFor, with the status of the codes in own beside the
// runtime's.
func statusOf(err error, own map[models.ErrorCode]int) int {
	if runtimeErr, ok := errors.AsType[*models.RuntimeError](err); ok {
		if status, ok := own[runtimeErr.Code]; ok {
			return status
		}
		if status, ok := statusOfCode[runtimeErr.Code]; ok {
			return status
		}
		if status, ok := statusOfOwnCode[runtimeErr.Code]; ok {
			return status
		}
		return http.StatusInternalServerError
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	case errors.Is(err, context.Canceled):
		return http.StatusRequestTimeout
	default:
		return http.StatusInternalServerError
	}
}

// refusal is the error of a request this package refuses before the Runner
// sees it. It did not run, and it says so as the Runner's own refusals do.
func refusal(code models.ErrorCode, format string, args ...any) error {
	err := models.ErrorOf(code, fmt.Sprintf(format, args...))
	err.NotRun = true
	return err
}
