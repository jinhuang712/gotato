package harness

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// goBack takes the Session back to before the message that run's takes the place
// of, or to the end of the part that it goes on with, and writes the notices of
// run, which is about to start: another model wrote the replies above it, and what
// the tools changed since stays changed. It returns the encoded versions the
// Messages above were written with (writtenAbove). The caller holds the
// Session's reservation.
func (h *Harness) goBack(ctx context.Context, id string, run plannedRun) (given string, err error) {
	p := run.message
	if err := h.closeStop(ctx, id, run.facts.lostStop); err != nil {
		return "", err
	}
	rewound, err := h.runner.Rewind(ctx, host.RewindRequest{
		SessionID: id, Before: models.MessageID(p.Before), After: models.MessageID(p.After),
		DropNotices: postoffice.OfOneRun(),
	})
	if err != nil {
		return "", err
	}
	events, err := h.runner.Events(ctx, id)
	if err != nil {
		return "", err
	}
	if rewound.Before != "" {
		h.retitle(id, wording.Read(sentAs(events, rewound.Before).Message), p.said())
	}
	wrote, given := writtenAbove(rewound.Messages, events)
	if err := h.noteModelChange(ctx, id, wrote, run.model); err != nil {
		return "", err
	}
	if letter, changed := postoffice.SessionRewound(id, rewound.Kept, rewound.Notices, events); changed {
		if err := h.office.Send(ctx, letter); err != nil {
			return "", err
		}
	}
	return given, nil
}

// sentAs returns the Event that committed a message the person sent.
func sentAs(events []core.Event, id models.MessageID) core.MessageCommitted {
	for _, event := range events {
		if e, ok := event.(core.MessageCommitted); ok && e.Message.ID == id {
			return e
		}
	}
	return core.MessageCommitted{}
}

// closeStop makes sure that no letter about the stopped Run comes later, when the
// Record lacks it: it waits for one on its way, and claims one that the watch has
// not come to.
// [CONCURRENCY] the watch may read a Run's end after the Session went back past that Run, and the letter would tell of a Run the model cannot see.
func (h *Harness) closeStop(ctx context.Context, id string, stopped models.RunID) error {
	if stopped == "" {
		return nil
	}
	done, claimed := h.sessions.claimStop(id, stopped)
	if claimed {
		close(done)
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("harness: wait for the notice of the last run: %w", ctx.Err())
	}
}
