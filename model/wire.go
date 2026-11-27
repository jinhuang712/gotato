package model

import (
	"net/http"

	"github.com/jinhuang712/gotato/gotato"
)

// Call is one model call as Encode sees it.
type Call struct {
	// Model is what the Client was built with: the name to send and the facts
	// that steer the wire (the cache retention, the reasoning rules).
	Model gotato.ModelConfig
	// Request is the Context to send, with the Sampling of this call.
	Request gotato.ModelRequest
	// APIKey is the Connection's key, for the wire to put where its
	// protocol wants a credential. Empty when there is none.
	APIKey string
	// CacheKey is Request.CacheKey, which the wire may put in the body (the
	// Connection's CacheKeyHeader puts it in a header whatever the wire).
	CacheKey string
	// Header is the headers the Connection and the request's context give
	// this call, before the wire's own are applied. It is for a wire that adds
	// to one of them (a list of beta flags) instead of replacing it, and must
	// not be changed.
	Header http.Header
}

// Request is what a wire encoded: one HTTP request, and how to read its reply.
type Request struct {
	// Body is the request body, a JSON object for the shipped wires.
	Body []byte
	// Header holds the headers the wire sets: its credential and its protocol
	// headers. They win over the Connection's own, so no configured header
	// can take away the credential. Content-Type and Accept are set by the
	// Client for every wire.
	Header http.Header
	// NewDecoder returns a Decoder for one attempt. The Client calls it again
	// when it sends the request again, so a Decoder keeps its state for one
	// reply only.
	NewDecoder func() Decoder
}

// SSEEvent is one Server-Sent Event: the lines up to a blank line, with the
// event name (an "event:" line, empty when there is none) and the data lines
// joined by a newline.
type SSEEvent struct {
	Name string
	Data string
	// End is set on the one event the Client makes when the body ends between
	// events; Name and Data are then empty.
	End bool
}
