package host

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/runtime/profile"
)

// Compact compacts a Session explicitly, under the Session lock, and closes a
// Segment (compaction.Compact), and merges the oldest Segments when they then pass
// their budget. It runs the Session's Agent's Compactor: its parts, its
// Recap writer, its time zone, the Model's window, the ceiling in force, the
// Segments' budget and the size of the kept tail. opts changes this call only:
// KeepMessages, MinTokens and a Recap writer, which like the Agent's gets the
// Agent's model when it names none. When the Agent's Model is sent only the
// current Round's reasoning (ModelFacts.RoundReasoning), the kept Messages lose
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
	err := r.withSessionLock(ctx, sessionID, func() (err error) {
		result, err = r.compactLocked(ctx, sessionID, opts)
		return err
	})
	if err != nil {
		return compaction.Result{}, err
	}
	return result, nil
}

// compactLocked is Compact under the Session lock: it claims the Session,
// compacts its Record with its Agent's Compactor when the Agent is known, and
// releases it.
func (r *Runner) compactLocked(ctx context.Context, sessionID string, opts compaction.CompactConfig) (compaction.Result, error) {
	writer, early, _, err := r.acquire(ctx, sessionID)
	if err != nil {
		return compaction.Result{}, err
	}
	agentName, _ := writer.Record().Get(metaAgent)
	r.publishOpened(writer, early, agentName)
	spec, err := r.agentOf(ctx, writer.Record())
	known := err == nil
	if err != nil && !errors.Is(err, ErrUnknownAgent) {
		_ = r.releaseWriter(ctx, writer)
		return compaction.Result{}, err
	}
	var compactor compaction.Compactor
	var compactOpts []compaction.CompactOption
	if known {
		compactor = compactorFor(spec)
		if opts.Recap != nil {
			opts.Recap = withAgentModel(opts.Recap, spec.Model)
		}
		compactOpts = append(compactOpts, compaction.WithRecapContext(r.recapContext(spec, writer.Record())))
	}
	result, err := compaction.Compact(ctx, writer.Record(), compactor, opts, compactOpts...)
	releaseErr := r.releaseWriter(ctx, writer)
	if known && releaseErr == nil {
		r.keepWarm(writer, spec)
	}
	if err != nil {
		return result, err
	}
	return result, releaseErr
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
// the request the Agent's next model call would send for the Session now,
// built by a live Session that is inspected and not run.
func (r *Runner) recapContext(spec profile.AgentProfile, rec *record.Record) func(context.Context) (models.ModelRequest, error) {
	return func(ctx context.Context) (models.ModelRequest, error) {
		live, _, err := r.buildSession(ctx, spec, rec, buildConfig{})
		if err != nil {
			return models.ModelRequest{}, err
		}
		defer func() { _ = live.Close(context.Background()) }()
		inspection, err := live.InspectContext(ctx)
		if err != nil {
			return models.ModelRequest{}, err
		}
		return inspection.Request, nil
	}
}

// defaultSoftCeilingTokens is the soft ceiling of a model priced alike at every
// size: a Context this large is paid for on every request, and a smaller one
// would compact a long task too often.
const defaultSoftCeilingTokens = 400_000

// CompactPolicyFor is policy as a Runner runs it for an Agent on a Model of
// facts: with the Model's window, when policy states none, and with a soft
// ceiling, which is policy's own, else the Model's price tier, else 400K tokens
// when the ceiling is higher. A service reads it to show at which size its
// Sessions are compacted.
func CompactPolicyFor(policy compaction.CompactPolicy, facts models.ModelFacts) compaction.CompactPolicy {
	policy.DropReasoning = policy.DropReasoning || facts.RoundReasoning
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
// gives, its Recap writer given the Agent's Model when it names none, and its
// Segments worded for where the Agent's Sessions have the read tools.
func compactorFor(spec profile.AgentProfile) compaction.Compactor {
	compactor := spec.Compact
	compactor.ThroughCall = readsThroughCall(spec)
	compactor.CompactPolicy = CompactPolicyFor(compactor.CompactPolicy, spec.Model.Config().Facts)
	compactor.Recap = withAgentModel(compactor.Recap, spec.Model)
	return compactor
}
