// Package postoffice is the part of the harness that writes notices: the
// messages that tell a model what the user did not say.
//
// It holds the table of every kind of notice, with who writes it and what
// triggers it, an Event or a condition that became true with no Event of its
// own, and it builds the letter of each kind the harness writes. An Office
// takes a Letter and hands it to the runtime as written: it does not weigh a
// letter, merge two, word one or choose when one arrives. The runtime keeps
// the notice in the Record and delivers it before the next model call.
package postoffice

import (
	"context"

	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/runtime/host"
)

// Letter is one notice for one Session, as it is handed to the runtime.
type Letter struct {
	// SessionID names the Session whose model is told.
	SessionID string
	// Kind is the notice's kind, one of the table's.
	Kind string
	// Text is what the model reads, with the facts it tells.
	Text wording.Text
}

// Deliver hands a notice to the runtime, as host.Runner.Notice does.
type Deliver func(ctx context.Context, request host.NoticeRequest) (host.NoticeResult, error)

// Office hands the harness's letters to the runtime.
type Office struct {
	deliver Deliver
}

// New returns an Office that hands its letters to deliver.
func New(deliver Deliver) *Office {
	return &Office{deliver: deliver}
}

// Send hands letter to the runtime as written, and returns once the runtime
// has it in the Session's Record.
func (o *Office) Send(ctx context.Context, letter Letter) error {
	_, err := o.deliver(ctx, host.NoticeRequest{SessionID: letter.SessionID, Kind: letter.Kind, Parts: letter.Text})
	return err
}
