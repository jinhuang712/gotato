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
// of, and writes the notices of the Run about to start on model: another model
// wrote the replies above it, and what the tools changed since stays changed.
// It returns the encoded Versions the Messages above were written with
// (givenAbove). The caller holds the Session's reservation.
func (h *Harness) goBack(ctx context.Context, id, model string, p contract.Prompt) (given string, err error) {
	if err := h.closeStop(ctx, id); err != nil {
		return "", err
	}
	rewound, err := h.runner.Rewind(ctx, host.RewindRequest{
		SessionID: id, Before: models.MessageID(p.Before),
		// The notice a Run left behind was sent may name a model, or a change of a rule or a skill, that no longer follows.
		DropNotices: []string{postoffice.NoticeModelChanged, postoffice.NoticeRulesChanged, postoffice.NoticeSkillChanged},
	})
	if err != nil {
		return "", err
	}
	events, err := h.runner.Events(ctx, id)
	if err != nil {
		return "", err
	}
	h.retitle(id, textOf(events, rewound.Before), p.Text)
	if letter, changed := postoffice.ModelChanged(id, wroteAbove(rewound, events), model); changed {
		if err := h.office.Send(ctx, letter); err != nil {
			return "", err
		}
	}
	if letter, changed := postoffice.SessionRewound(id, rewound, events); changed {
		if err := h.office.Send(ctx, letter); err != nil {
			return "", err
		}
	}
	return givenAbove(rewound, events), nil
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

// textOf returns the text of a message the person sent.
func textOf(events []core.Event, id models.MessageID) string {
	for _, event := range events {
		if e, ok := event.(core.MessageCommitted); ok && e.Message.ID == id {
			return models.TextOf(e.Message)
		}
	}
	return ""
}

// wroteAbove returns the model that wrote the last reply the Context holds
// after going back, or none when it holds no reply.
func wroteAbove(rewound core.SessionRewound, events []core.Event) string {
	for _, message := range slices.Backward(rewound.Messages) {
		if message.Role == models.RoleAssistant {
			model, _ := parseProfile(agentsOf(events)[message.ID])
			return model
		}
	}
	return ""
}

// agentsOf returns the AgentProfile that wrote each reply.
func agentsOf(events []core.Event) map[models.MessageID]string {
	wrote, agent := map[models.MessageID]string{}, ""
	for _, event := range events {
		switch e := event.(type) {
		case core.SessionCreated:
			agent = e.Metadata[agentKey]
		case core.MetadataChanged:
			if e.Key == agentKey {
				agent = e.Value
			}
		case core.ReplyEnded:
			wrote[e.Message.ID] = agent
		case core.ReplyCutOff:
			wrote[e.Message.ID] = agent
		}
	}
	return wrote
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
