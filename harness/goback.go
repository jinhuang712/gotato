package harness

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// goBack takes the Session back to before the message that p takes the place of,
// or to the end of the part that p goes on with, and writes the notices of the
// Run about to start on model: another model wrote the replies above it, and what
// the tools changed since stays changed. It returns the encoded Versions the
// Messages above were written with (writtenAbove). The caller holds the Session's
// reservation.
func (h *Harness) goBack(ctx context.Context, id, model string, p contract.Prompt) (given string, err error) {
	if err := h.closeStop(ctx, id); err != nil {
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
		h.retitle(id, models.TextOf(sentAs(events, rewound.Before).Message), p.Text)
	}
	wrote, given := writtenAbove(rewound.Messages, events)
	if err := h.noteModelChange(ctx, id, wrote, model); err != nil {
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

// closeStop makes sure that no letter about the Session's last Run comes
// later: it waits for one on its way, and claims one the watch has not found.
// [CONCURRENCY] the watch may read a Run's end after the Session went back past that Run, and the letter would tell of a Run the model cannot see.
func (h *Harness) closeStop(ctx context.Context, id string) error {
	last := h.sessions.lastEndedOf(id)
	if last == "" {
		return nil
	}
	done, claimed := h.sessions.claimStop(id, last)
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
