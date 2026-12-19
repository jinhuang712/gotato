package harness

import (
	"context"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// goBack takes the Session back to before the message that p takes the place
// of, or to the end of the part that p goes on with, and writes the notices of the Run about to start on model: another model
// wrote the replies above it, and what the tools changed since stays changed.
// It returns the encoded Versions the Messages above were written with
// (writtenAbove). The caller holds the Session's reservation.
func (h *Harness) goBack(ctx context.Context, id, model string, p contract.Prompt) (given string, err error) {
	if err := h.closeStop(ctx, id); err != nil {
		return "", err
	}
	rewound, err := h.runner.Rewind(ctx, host.RewindRequest{
		SessionID: id, Before: models.MessageID(p.Before), After: models.MessageID(p.After),
		DropNotices: staleNotices,
	})
	if err != nil {
		return "", err
	}
	events, err := h.runner.Events(ctx, id)
	if err != nil {
		return "", err
	}
	if len(rewound.Messages) == 0 {
		h.resetMCPFreeze(id)
	}
	if rewound.Before != "" {
		h.retitle(id, models.TextOf(sentAs(events, rewound.Before).Message), p.Text)
	}
	wrote, given := writtenAbove(rewound.Messages, events)
	if letter, changed := postoffice.ModelChanged(id, wrote, model); changed {
		if err := h.office.Send(ctx, letter); err != nil {
			return "", err
		}
	}
	if letter, changed := postoffice.SessionRewound(id, rewound.Kept, rewound.Notices, events); changed {
		if err := h.office.Send(ctx, letter); err != nil {
			return "", err
		}
	}
	return given, nil
}

// retitle gives the Session the first line of now for its title when its
// title is still the first line of before, the message now takes the place
// of. A title the person gave or the Agent reported stays.
func (h *Harness) retitle(id, before, now string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.sessions[id]; f != nil && !f.byPerson && f.reported == "" && f.title == firstLine(before) {
		f.reported = firstLine(now)
	}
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

// writing is what a Message was written with: the AgentProfile and the encoded
// Versions of its Run.
type writing struct{ agent, versions string }

// writtenAbove returns the model that wrote the last reply among messages, the
// Context of a Session that goes on from an earlier point, and the encoded
// Versions its last Message was written with. Either is empty when the Context
// holds no such Message. The metadata cannot say: it names the last Run, which
// may be one the Session left out.
func writtenAbove(messages []models.Message, events []core.Event) (model, versions string) {
	with, last := writings(events), true
	for _, message := range slices.Backward(messages) {
		w, ok := with[message.ID]
		if !ok {
			continue
		}
		if last {
			versions, last = w.versions, false
		}
		if message.Role == models.RoleAssistant {
			model, _ = parseProfile(w.agent)
			return model, versions
		}
	}
	return "", versions
}

// writings returns what each message of the person and each reply was written
// with.
func writings(events []core.Event) map[models.MessageID]writing {
	with, now := map[models.MessageID]writing{}, writing{}
	for _, event := range events {
		switch e := event.(type) {
		case core.SessionCreated:
			now = writing{agent: e.Metadata[agentKey], versions: e.Metadata[contract.SessionVersions]}
		case core.MetadataChanged:
			switch e.Key {
			case agentKey:
				now.agent = e.Value
			case contract.SessionVersions:
				now.versions = e.Value
			}
		case core.MessageCommitted:
			with[e.Message.ID] = now
		case core.ReplyEnded:
			with[e.Message.ID] = now
		case core.ReplyCutOff:
			with[e.Message.ID] = now
		}
	}
	return with
}

// stopLetter is the letter of one Run's stop. done is closed once the letter
// is in the Record, or once it will not be written.
type stopLetter struct {
	run  models.RunID
	done chan struct{}
}

// claimStop claims the letter of a Run's stop. It reports false when it was
// claimed before; the caller that claims it closes done.
func (h *Harness) claimStop(id string, run models.RunID) (done chan struct{}, claimed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if letter, ok := h.stops[id]; ok && letter.run == run {
		return letter.done, false
	}
	if h.stops == nil {
		h.stops = map[string]stopLetter{}
	}
	done = make(chan struct{})
	h.stops[id] = stopLetter{run: run, done: done}
	return done, true
}

// closeStop makes sure that no letter about the Session's last Run comes
// later: it waits for one on its way, and claims one the watch has not found.
// [CONCURRENCY] the watch may read a Run's end after the Session went back past that Run, and the letter would tell of a Run the model cannot see.
func (h *Harness) closeStop(ctx context.Context, id string) error {
	h.mu.Lock()
	last := h.lastEnded[id]
	h.mu.Unlock()
	if last == "" {
		return nil
	}
	done, claimed := h.claimStop(id, last)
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
