package compaction

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// DefaultRecapMaxTokens is the least output limit of the model call that writes
// a Recap when none is set: a Model whose own limit is higher keeps it. A Recap
// that is cut off fails, and a model's reasoning counts in the limit, so it is
// high; output not used costs nothing.
const DefaultRecapMaxTokens = 8192

// ModelRecap is the Agent's model writing the Recap. It sends the Context the
// next call would send, so the provider's cache is read, followed by one plain
// user message that asks for the Recap. That message is never stored. The
// reply must follow the frame of a Recap: it starts with one of the five
// headings, uses no other `## ` heading, and has `## What happened`. A Recap
// from a model is a choice a team makes: no default turns it on.
type ModelRecap struct {
	// Model writes the Recap. A Runner fills it with the Agent's model when
	// it is nil.
	Model models.Model
	// MergeModel writes the Recap of a merge when set, leaving Model for
	// regular compactions so a merge (which shares no conversation prefix
	// cache) can run at a lower reasoning effort or on a faster model. Nil
	// means Model.
	MergeModel models.Model
	// MaxTokens is the output limit; 0 means the Model's own, and at least
	// DefaultRecapMaxTokens.
	MaxTokens uint32
	// Label is the writer's name in the compaction's record; the default is
	// "model".
	Label string
	// Timeout bounds the model call. 0 means the model call deadline of a
	// Session (core.DefaultLimits().ModelCallDeadline), two minutes; a Recap
	// that needs longer is the application's call to allow. Negative is
	// refused (Validate).
	Timeout time.Duration
}

// WithAgentModel implements RecapWriter: a ModelRecap that names no Model gets
// the Agent's, so an Agent turns the model's Recap on with
// Recap: compaction.ModelRecap{}. The copy leaves the caller's writer as it was.
func (m ModelRecap) WithAgentModel(model models.Model) RecapWriter {
	if m.Model == nil {
		m.Model = model
	}
	return m
}

// Validate implements RecapWriter: a ModelRecap needs a Model, and a negative
// Timeout is refused. Compact and the AutoCompactor call it before they do
// anything.
func (m ModelRecap) Validate() error {
	if m.Model == nil {
		return ErrNoRecapModel
	}
	if m.Timeout < 0 {
		return models.ErrorOf(models.CodeInvalidArgument, "compaction: ModelRecap.Timeout cannot be negative")
	}
	return nil
}

// timeout is the bound on the model call: Timeout, or the model call deadline
// a Session applies.
func (m ModelRecap) timeout() time.Duration {
	if m.Timeout > 0 {
		return m.Timeout
	}
	return core.DefaultLimits().ModelCallDeadline
}

// mergeModel is the model that writes a merge's Recap: MergeModel when set,
// else Model.
func (m ModelRecap) mergeModel() models.Model {
	if m.MergeModel != nil {
		return m.MergeModel
	}
	return m.Model
}

// maxTokensOf is the output limit of a Recap call on model.
func (m ModelRecap) maxTokensOf(model models.Model) uint32 {
	if m.MaxTokens > 0 {
		return m.MaxTokens
	}
	return max(model.Config().Sampling.MaxTokens, DefaultRecapMaxTokens)
}

// Name implements RecapWriter.
func (m ModelRecap) Name() string {
	if m.Label != "" {
		return m.Label
	}
	return "model"
}

// WriteRecap implements RecapWriter. It returns the Recap as an assistant
// Message holding the model call's usage. When the call was made but its reply
// fails the rules, the error comes with a Message that holds the usage only.
func (m ModelRecap) WriteRecap(ctx context.Context, recap RecapRequest) (models.Message, error) {
	if err := m.Validate(); err != nil {
		return models.Message{}, err
	}
	limit := m.maxTokensOf(m.Model)
	if recap.afterRefusal {
		// The room a large output limit reserves would get the Recap refused as
		// too long as well.
		limit = min(limit, DefaultRecapMaxTokens)
	}
	request, err := recapModelRequest(recap, limit)
	if err != nil {
		return models.Message{}, err
	}
	reply, err := m.complete(ctx, m.Model, request)
	if err != nil {
		return reply, err
	}
	return recap.separateHistoryBudget(reply), nil
}

// WriteMergeRecap implements MergeRecapWriter: MergeModel (or Model when nil)
// writes one Recap from the Recaps of the oldest Segments alone, under the
// same frame.
func (m ModelRecap) WriteMergeRecap(ctx context.Context, request MergeRequest) (models.Message, error) {
	if err := m.Validate(); err != nil {
		return models.Message{}, err
	}
	model := m.mergeModel()
	sampling := models.Sampling{MaxTokens: m.maxTokensOf(model)}.Over(model.Config().Sampling)
	return m.complete(ctx, model, mergeRecapModelRequest(request, sampling))
}

// ModelRecap implements this Extension, which the compiler checks here.
var _ MergeRecapWriter = ModelRecap{}
