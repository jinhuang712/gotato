package core

import (
	"reflect"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// Header is what every Event carries: when it happened and the Session it
// concerns, if any. A stored Event also has its Number, and an Event of a Run
// its Run and its Turn.
type Header struct {
	Time      time.Time        `json:"time"`
	SessionID models.SessionID `json:"session_id,omitempty"`
	// Number is a stored Event's position in the Session's Record. A delta
	// carries the Number of the stored Event it follows. An Instance Event
	// has none.
	Number uint64            `json:"number,omitempty"`
	RunID  models.RunID      `json:"run_id,omitempty"`
	Turn   models.TurnNumber `json:"turn,omitempty"`
}

// Head returns the Header; every Event type gets it by embedding Header.
func (h Header) Head() Header { return h }

// isEvent seals Event: a type is an Event by embedding Header.
func (Header) isEvent() {}

// NewHeader returns a Header stamped with the current UTC time.
func NewHeader(session models.SessionID, run models.RunID, turn models.TurnNumber) Header {
	return Header{Time: time.Now().UTC(), SessionID: session, RunID: run, Turn: turn}
}

// withNumber returns a copy of event whose Number is number.
func withNumber(event Event, number uint64) Event {
	return withHeader(event, func(h *Header) { h.Number = number })
}

// withSession returns a copy of event whose SessionID is id, when it has none.
func withSession(event Event, id models.SessionID) Event {
	if event.Head().SessionID != "" || id == "" {
		return event
	}
	return withHeader(event, func(h *Header) { h.SessionID = id })
}

// withHeader copies an Event and edits the copy's Header. Event types are
// plain structs that embed Header, so one reflective copy serves them all.
func withHeader(event Event, edit func(*Header)) Event {
	value := reflect.ValueOf(event)
	if value.Kind() != reflect.Struct {
		return event
	}
	field := value.FieldByName("Header")
	if !field.IsValid() {
		return event
	}
	copied := reflect.New(value.Type()).Elem()
	copied.Set(value)
	header := event.Head()
	edit(&header)
	copied.FieldByName("Header").Set(reflect.ValueOf(header))
	out, ok := reflect.TypeAssert[Event](copied)
	if !ok {
		return event
	}
	return out
}
