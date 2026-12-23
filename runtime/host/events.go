package host

import (
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// The Runner's Instance Events (decision 048): the Events that happen where no
// Record can take them, such as a request that arrives or a store that is slow.
// They are published on the Instance's stream (Runner.SubscribeInstance) and
// nowhere else. The core keeps the two it publishes itself, SessionUnloaded and
// EventsSkipped.
//
// Each type embeds core.Header and states its Kind and Class, as an Event
// type of any package does, so core.MarshalEvent writes it as one flat object
// whose "kind" names it, with the same kinds and fields as before.
// core.UnmarshalEvent reads it back as a core.UnknownEvent: Gotato ships no
// Go client that needs more. Encode one with core.MarshalEvent, not with
// encoding/json alone, which would leave the kind out.

// The kinds of the Runner's Instance Events, as they are named in JSON.
const (
	EventKindRunRequested     core.EventKind = "run_requested"
	EventKindRunWaiting       core.EventKind = "run_waiting"
	EventKindRunRejected      core.EventKind = "run_rejected"
	EventKindSessionFenced    core.EventKind = "session_fenced"
	EventKindLivenessLapsed   core.EventKind = "liveness_lapsed"
	EventKindSessionDeleted   core.EventKind = "session_deleted"
	EventKindSessionLoaded    core.EventKind = "session_loaded"
	EventKindSessionSaved     core.EventKind = "session_saved"
	EventKindStoreWriteFailed core.EventKind = "store_write_failed"
)

// RunRequested is published when a request for a new Run arrives. An Instance
// Event.
type RunRequested struct {
	core.Header

	Agent string `json:"agent,omitempty"`
}

// RunWaiting is published when a request waits for a busy Session. An Instance
// Event.
type RunWaiting struct {
	core.Header

	Why string `json:"why,omitempty"`
}

// RunRejected is published when a request is refused, with why: "busy",
// "at_capacity", "draining", or "activation_limit" when the Instance is past
// its hard limit of active Sessions. An Instance Event.
type RunRejected struct {
	core.Header

	Why string `json:"why"`
}

// SessionFenced is published when a write is refused because another Instance
// holds the Claim. An Instance Event.
type SessionFenced struct {
	core.Header

	Instance string `json:"instance"`
	// Position is the position of the Record that the refused write needed.
	Position uint64 `json:"position,omitempty"`
}

// LivenessLapsed is published when this Instance's Liveness row is not renewed
// in time, so it writes nothing more. An Instance Event.
type LivenessLapsed struct {
	core.Header

	Instance string `json:"instance"`
}

// SessionDeleted is published when the Session's Record is deleted. An Instance
// Event.
type SessionDeleted struct{ core.Header }

// SessionLoaded is published with how long the store took to load the Session.
// An Instance Event.
type SessionLoaded struct {
	core.Header

	Messages  int     `json:"messages"`
	ElapsedMS float64 `json:"elapsed_ms"`
	Failed    bool    `json:"failed,omitempty"`
}

// SessionSaved is published with how long the store took to write a Run's
// steps, summed, and how many writes that was. An Instance Event.
type SessionSaved struct {
	core.Header

	Messages  int     `json:"messages"`
	ElapsedMS float64 `json:"elapsed_ms"`
	Writes    int     `json:"writes"`
	Failed    bool    `json:"failed,omitempty"`
}

// StoreWriteFailed is published when a write fails, for another reason than a
// taken position. An Instance Event; the store's own error text stays out,
// because Events reach clients.
type StoreWriteFailed struct {
	core.Header

	Code models.ErrorCode `json:"code,omitempty"`
}

// Kind implements core.Event.
func (RunRequested) Kind() core.EventKind { return EventKindRunRequested }

// Class implements core.Event.
func (RunRequested) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (RunWaiting) Kind() core.EventKind { return EventKindRunWaiting }

// Class implements core.Event.
func (RunWaiting) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (RunRejected) Kind() core.EventKind { return EventKindRunRejected }

// Class implements core.Event.
func (RunRejected) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (SessionFenced) Kind() core.EventKind { return EventKindSessionFenced }

// Class implements core.Event.
func (SessionFenced) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (LivenessLapsed) Kind() core.EventKind { return EventKindLivenessLapsed }

// Class implements core.Event.
func (LivenessLapsed) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (SessionDeleted) Kind() core.EventKind { return EventKindSessionDeleted }

// Class implements core.Event.
func (SessionDeleted) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (SessionLoaded) Kind() core.EventKind { return EventKindSessionLoaded }

// Class implements core.Event.
func (SessionLoaded) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (SessionSaved) Kind() core.EventKind { return EventKindSessionSaved }

// Class implements core.Event.
func (SessionSaved) Class() core.EventClass { return core.EventClassInstance }

// Kind implements core.Event.
func (StoreWriteFailed) Kind() core.EventKind { return EventKindStoreWriteFailed }

// Class implements core.Event.
func (StoreWriteFailed) Class() core.EventClass { return core.EventClassInstance }
