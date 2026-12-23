package host

import (
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The Runner's Instance Events (decision 048): the Events that happen where no
// Record can take them, such as a request that arrives or a store that is slow.
// They are published on the Instance's stream (Runner.SubscribeInstance) and
// nowhere else. The core keeps the two it publishes itself, SessionUnloaded and
// EventsSkipped.
//
// Each type embeds core.Header and states its Kind and Class, as an Event
// type of any package does, so core.MarshalEvent writes it as one flat object
// whose "kind" names it.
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

	Why RunWaitingWhy `json:"why,omitempty"`
}

// RunWaitingWhy says why a request waits.
type RunWaitingWhy string

const (
	// RunWaitingWhyBusy means that a Run or a change of the Session goes on this
	// Instance.
	RunWaitingWhyBusy RunWaitingWhy = "busy"
	// RunWaitingWhyBusyElsewhere means that another live Instance uses the
	// Session.
	RunWaitingWhyBusyElsewhere RunWaitingWhy = "busy_elsewhere"
)

// RunRejected is published when a request is refused, with why. An Instance
// Event.
type RunRejected struct {
	core.Header

	Why RunRejectedWhy `json:"why"`
}

// RunRejectedWhy says why a request was refused.
type RunRejectedWhy string

const (
	// RunRejectedWhyBusy means that the Session was busy on this Instance, and
	// the queue policy is to refuse.
	RunRejectedWhyBusy RunRejectedWhy = "busy"
	// RunRejectedWhyBusyElsewhere means that another live Instance used the
	// Session for as long as the request could wait.
	RunRejectedWhyBusyElsewhere RunRejectedWhy = "busy_elsewhere"
	// RunRejectedWhyAtCapacity means that the Admitter refused the Run.
	RunRejectedWhyAtCapacity RunRejectedWhy = "at_capacity"
	// RunRejectedWhyDraining means that the Instance drains.
	RunRejectedWhyDraining RunRejectedWhy = "draining"
	// RunRejectedWhyActivationLimit means that the Instance is at its hard limit
	// of active Sessions.
	RunRejectedWhyActivationLimit RunRejectedWhy = "activation_limit"
	// RunRejectedWhyNotWriter means that the Session's Run goes on another live
	// Instance, which the refusal names.
	RunRejectedWhyNotWriter RunRejectedWhy = "not_writer"
)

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

// sessionHeader is the Header of an Event of a Session that belongs to no Run.
func sessionHeader(sessionID string) core.Header {
	return core.NewHeader(models.SessionID(sessionID), "", 0)
}

// loadedEvent and savedEvent build the Instance Event for a load or a save,
// with the time the store took. A failure is only flagged: the store's error
// text can name paths and hosts, and Events reach clients.
func loadedEvent(sessionID string, messages int, elapsed time.Duration, err error) SessionLoaded {
	return SessionLoaded{
		Header:    sessionHeader(sessionID),
		Messages:  messages,
		ElapsedMS: float64(elapsed) / float64(time.Millisecond),
		Failed:    err != nil,
	}
}

func savedEvent(sessionID string, runID models.RunID, messages int, stats store.WriteStats, err error) SessionSaved {
	return SessionSaved{
		Header:    core.NewHeader(models.SessionID(sessionID), runID, 0),
		Messages:  messages,
		ElapsedMS: float64(stats.Elapsed) / float64(time.Millisecond),
		Writes:    stats.Writes,
		Failed:    err != nil,
	}
}
