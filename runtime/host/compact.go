package host

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

// Compact compacts a Session explicitly, under the Session lock, and closes a
// Segment (compaction.Compact), and merges the oldest Segments when they then
// pass their budget. It runs the Session's Agent's Compactor: its parts, its
// Recap writer, its time zone, the Model's window, the ceiling in force, the
// Segments' budget and the size of the kept tail. opts changes this call only:
// KeepMessages, MinTokens and a Recap writer, which like the Agent's gets the
// Agent's model when it names none. When the Agent's Model is sent only the
// current Round's reasoning (ModelFacts.RoundReasoning), or refuses reasoning
// under another prefix (ModelFacts.ThinkingBinding), the kept Messages lose
// their reasoning.
//
// A draining Runner refuses it with ErrDraining (not run): it would claim an
// idle Session for the length of a compaction, after the Instance said it
// leaves. A Session running on another live Instance is waited for, up to
// Heartbeat.Wait, and then refused with busy, as for a Run.
func (r *Runner) Compact(ctx context.Context, sessionID string, opts compaction.CompactConfig) (compaction.Result, error) {
	if r.Draining() {
		return compaction.Result{}, ErrDraining
	}
	var result compaction.Result
	err := r.withClaim(ctx, sessionID, r.bounds.Queue, func(c *claimed) (err error) {
		result, err = r.compactClaimed(ctx, c, opts)
		return err
	})
	if err != nil {
		return compaction.Result{}, err
	}
	return result, nil
}

// compactClaimed compacts the Record of a Session this call holds, with its
// Agent's Compactor when the Agent is known.
func (r *Runner) compactClaimed(ctx context.Context, c *claimed, opts compaction.CompactConfig) (compaction.Result, error) {
	rec := c.writer.Record()
	agent, err := c.agentProfile(ctx)
	if errors.Is(err, ErrUnknownAgent) {
		return compaction.Compact(ctx, rec, compaction.Compactor{}, opts)
	}
	if err != nil {
		return compaction.Result{}, err
	}
	opts.Recap = withAgentModel(opts.Recap, agent.Model)
	return compaction.Compact(ctx, rec, compactorFor(agent), opts, compaction.WithRecapContext(r.recapContext(agent, rec)))
}

// withAgentModel gives a RecapWriter that names no Model the Agent's own
// (RecapWriter.WithAgentModel), so an Agent turns the model's Recap on with
// Recap: compaction.ModelRecap{}. A writer whose method panics is kept as it was:
// its own failure is then the compaction's to drop, not the Runner's to crash on.
func withAgentModel(writer compaction.RecapWriter, model models.Model) (out compaction.RecapWriter) {
	if writer == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			out = writer
		}
	}()
	return writer.WithAgentModel(model)
}

// recapContext returns what a Recap written by a model sends as its prefix:
// the request the Agent's next model call would send if the Session rec holds
// held the given Messages.
func (r *Runner) recapContext(agent profile.AgentProfile, rec *record.Record) func(context.Context, []models.Message) (models.ModelRequest, error) {
	return func(ctx context.Context, messages []models.Message) (models.ModelRequest, error) {
		live, _, err := r.buildSession(ctx, agent, rec, buildConfig{})
		if err != nil {
			return models.ModelRequest{}, err
		}
		defer func() { _ = live.Close(context.Background()) }()
		return requestFor(live, ctx, messages)
	}
}

// inspectNext reports what the next Run of the Session rec holds would send, by
// a live Session that is inspected and not run, with the AutoCompactor of that
// Run.
func (r *Runner) inspectNext(ctx context.Context, agent profile.AgentProfile, rec *record.Record, override InspectConfig) (core.ContextInspection, *compaction.AutoCompactor, error) {
	live, auto, err := r.buildSession(ctx, agent, rec, buildConfig{override: override})
	if err != nil {
		return core.ContextInspection{}, nil, err
	}
	defer func() { _ = live.Close(context.Background()) }()
	inspection, err := live.InspectContext(ctx)
	return inspection, auto, err
}

// defaultSoftCeilingTokens is the soft ceiling of a model priced alike at every
// size: a Context this large is paid for on every request, and a smaller one
// would compact a long task too often.
const defaultSoftCeilingTokens = 400_000

// CompactPolicyFor is policy as a Runner runs it for an Agent on a Model of
// facts: with the Model's window, when policy states none, and with a soft
// ceiling, which is policy's own, else the Model's price tier, else 400K tokens
// when the ceiling is higher, and without the reasoning that the Model's facts
// say is not taken back. A service reads it to show at which size its Sessions
// are compacted.
func CompactPolicyFor(policy compaction.CompactPolicy, facts models.ModelFacts) compaction.CompactPolicy {
	policy.DropReasoning = policy.DropReasoning || facts.RoundReasoning || facts.ThinkingBinding
	if policy.WindowTokens <= 0 {
		policy.WindowTokens = facts.Window.Tokens()
	}
	if policy.SoftCeilingTokens == 0 {
		policy.SoftCeilingTokens = facts.PriceTierTokens
	}
	if policy.SoftCeilingTokens == 0 && policy.EffectiveCeilingTokens() > defaultSoftCeilingTokens {
		policy.SoftCeilingTokens = defaultSoftCeilingTokens
	}
	return policy
}

// compactorFor is the Agent's Compactor with the numbers CompactPolicyFor
// gives, the bytes the Agent's Limits allow a transcript, its Recap writer
// given the Agent's Model when it names none, and its Segments worded for where
// the Agent's Sessions have the read tools.
func compactorFor(agent profile.AgentProfile) compaction.Compactor {
	compactor := agent.Compact
	compactor.MaxTranscriptBytes = 0
	if agent.Limits != nil {
		compactor.MaxTranscriptBytes = agent.Limits.MaxTranscriptBytes
	}
	compactor.ThroughCall = readsThroughCall(agent)
	compactor.CompactPolicy = CompactPolicyFor(compactor.CompactPolicy, agent.Model.Config().Facts)
	compactor.Recap = withAgentModel(compactor.Recap, agent.Model)
	return compactor
}
