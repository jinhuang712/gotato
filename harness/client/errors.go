package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

var (
	// ErrStart is the error of a request whose Daemon was gone, when no other
	// Daemon could be found or started in its place, or the Client looks for
	// none (New).
	ErrStart = errors.New("client: the Daemon is gone and no other could be started")

	// errFrameTooLarge ends a stream with a frame of more than maxSSEFrameBytes.
	errFrameTooLarge = errors.New("client: sse frame exceeds maximum size")
	// errMoved ends a stream whose Session started or ended a Run in another
	// Daemon of the desk. It is a clean end (io.EOF), and the stream goes on
	// where it is opened again.
	errMoved = fmt.Errorf("client: the stream moved to another Daemon: %w", io.EOF)
	// errEnding ends a stream whose Daemon ends. It is a clean end (io.EOF).
	errEnding = fmt.Errorf("client: the Daemon ends: %w", io.EOF)
)

// errorBodyBytes caps how much of an error answer is read.
const errorBodyBytes = 1 << 20

// Error is an answer of the Daemon that is not 2xx, or an error frame of a
// stream (Status 0), read from the runtime's error JSON.
type Error struct {
	Status    int    `json:"-"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	NotRun    bool   `json:"not_run"`
	Retryable bool   `json:"retryable"`
	Epoch     string `json:"record_epoch"`
	Writer    string `json:"writer"`
}

// Error reports the code and the message.
func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("client: %d %s", e.Status, e.Message)
	}
	return fmt.Sprintf("client: %s: %s", e.Code, e.Message)
}

// NotRun reports whether err says that nothing came of the request: the Daemon says
// so, or no Daemon was reached. After any other error, such as a connection that was
// cut, the request may have been carried out.
func NotRun(err error) bool {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.NotRun
	}
	dial, ok := errors.AsType[*net.OpError](err)
	return errors.Is(err, ErrStart) || ok && dial.Op == "dial"
}

// IsCode reports whether err is, or wraps, an *Error with the code.
func IsCode(err error, code string) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Code == code
}

// errorOf reads the *Error of an answer that is not 2xx.
func errorOf(resp *http.Response) *Error {
	e := &Error{Status: resp.StatusCode}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyBytes))
	// [CONTRACT] an answer whose body is not the error JSON still names its status.
	if json.Unmarshal(data, e) != nil || e.Message == "" {
		e.Message = http.StatusText(resp.StatusCode)
	}
	if e.Writer == "" {
		e.Writer = resp.Header.Get(contract.RuntimeHeaderWriter)
	}
	return e
}
