package testkit

import (
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// requestLog keeps the ModelRequests that a fake Model received. It copies
// their Messages on the way in and on the way out, so neither the code under
// test nor a reader of the log can change what it holds.
type requestLog struct {
	mu       sync.Mutex
	requests []models.ModelRequest
}

// add keeps request and returns how many requests the log holds now.
func (l *requestLog) add(request models.ModelRequest) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.requests = append(l.requests, cloneRequest(request))
	return len(l.requests)
}

// Calls returns how many times Stream was called.
func (l *requestLog) Calls() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.requests)
}

// Requests returns the ModelRequests received so far.
func (l *requestLog) Requests() []models.ModelRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]models.ModelRequest, len(l.requests))
	for i, request := range l.requests {
		out[i] = cloneRequest(request)
	}
	return out
}

// LastRequest returns the most recent ModelRequest, if any.
func (l *requestLog) LastRequest() (models.ModelRequest, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.requests) == 0 {
		return models.ModelRequest{}, false
	}
	return cloneRequest(l.requests[len(l.requests)-1]), true
}

// cloneRequest copies a request with its list of Messages.
func cloneRequest(request models.ModelRequest) models.ModelRequest {
	out := request
	out.Messages = slices.Clone(request.Messages)
	for i, message := range out.Messages {
		out.Messages[i] = message.Clone()
	}
	return out
}
