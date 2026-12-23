package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// buildConfig is what one build of a live Session takes besides its
// AgentProfile, Record and extra options: the writer and the inspection's
// override.
type buildConfig struct {
	writer   *store.Writer
	override InspectConfig
}

// buildSession builds the live Session for one Run from its AgentProfile: every
// SessionOption is the Runner's, built from the profile's typed fields and the
// Record's tool switches. config.override replaces the instruction for an
// inspection only; a Run passes none. With a writer, the writer is its
// Transcript, so every step of a Run is written as it happens; without one the
// Record is, and keeps the Session's Events in memory. extra options come after
// the Agent's own, and NewSession refuses one that repeats a single-valued
// option.
func (r *Runner) buildSession(ctx context.Context, agent profile.AgentProfile, s *record.Record, config buildConfig, extra ...core.SessionOption) (*core.Session, *compaction.AutoCompactor, error) {
	instruction := agent.Instruction
	if config.override.Instruction != "" {
		instruction = config.override.Instruction
	}
	// Every Run has its Session compacted when the provider refuses a request
	// as too long, and past the ceiling when there is one.
	auto := compaction.AutoCompact(s, r.recaps.carry(compactorFor(agent), s))
	options := []core.SessionOption{
		core.WithModel(agent.Model),
		core.WithInstruction(instruction),
		core.WithTranscript(sessionTranscript(s, config.writer)),
		core.WithContextBuilder(contextBuilderOf(agent)),
		core.WithCacheKey(sessionCacheKey(s)),
		core.WithSampling(agent.Sampling),
		core.WithExtension(auto),
	}
	for _, extension := range agent.Extensions {
		options = append(options, core.WithExtension(extension))
	}
	for _, set := range agent.ToolSets {
		options = append(options, toolSetOption(set))
	}
	if agent.ToolSearcher != nil {
		options = append(options, core.WithToolSearcher(agent.ToolSearcher))
	}
	source := &sessionTools{agent: agent, session: s}
	if len(agent.PickSources) > 0 {
		options = append(options, core.WithPickSource(pickedTools{source}))
	}
	options = append(options, readBackOptions(agent, r.readBack(agent, s))...)
	options = append(options, core.WithToolSource(source),
		// A Tool switched off for the Session is never found by pick nor run by call.
		core.WithToolFilter(source.active))
	if agent.MaxEffect != models.ToolEffectUnspecified {
		options = append(options, core.WithMaxEffect(agent.MaxEffect))
	}
	if agent.Limits != nil {
		options = append(options, core.WithLimits(*agent.Limits))
	}
	options = append(options, extra...)
	live, err := core.NewSession(ctx, options...)
	if err != nil {
		return nil, nil, err
	}
	return live, auto, nil
}

// toolSetOption installs set on a live Session the way its mode says.
func toolSetOption(set profile.ToolSet) core.SessionOption {
	switch set.Mode {
	case profile.ToolSetFolded:
		return core.WithFoldedToolSet(set.Set)
	case profile.ToolSetActive:
		return core.WithActiveToolSet(set.Set)
	default:
		return core.WithToolSet(set.Set)
	}
}

// sessionTranscript is the Transcript of a live Session over s: the writer
// when there is one, or else s, unjournaled.
func sessionTranscript(s *record.Record, writer *store.Writer) core.Transcript {
	if writer != nil {
		return writer
	}
	// Without a writer nothing is stored: the live Session numbers its Events
	// on its own stream, and does not use the Record's numbers, which are
	// positions in the log that this Run does not write.
	return unjournaled{s}
}

// contextBuilderOf is the profile's ContextBuilder, or the full history when
// it sets none.
func contextBuilderOf(agent profile.AgentProfile) core.ContextBuilder {
	if agent.ContextBuilder != nil {
		return agent.ContextBuilder
	}
	return core.FullHistoryContext()
}

// unjournaled is a Record as a Transcript that is not a Journal, so a Session
// over it keeps no Events in the Record.
type unjournaled struct{ rec *record.Record }

func (u unjournaled) Len() int { return u.rec.Len() }

func (u unjournaled) Messages() []models.Message { return u.rec.Messages() }

func (u unjournaled) Append(m models.Message) error { return u.rec.Append(m) }

// Capabilities says what a Run that is not saved has: the Record's ID, and no
// Journal, no Events and no spill, so the live Session numbers its Events in
// memory and stores none.
func (u unjournaled) Capabilities() core.Capabilities {
	return core.Capabilities{ID: u.rec.ID()}
}

// CacheKey is the ModelRequest.CacheKey the Runner gives every Turn of a
// Session, so the provider serves a conversation from one prompt cache. It is
// a hash of the Session ID, because an ID the caller chose may name a user or
// a tenant, and the key goes to the provider. A Session forked by the Runner
// keeps its parent's key instead (metaCacheKey).
func CacheKey(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return "gotato-" + hex.EncodeToString(sum[:16])
}

// sessionCacheKey is the cache key a Session's Turns carry: the one in its
// metadata (metaCacheKey), which a fork inherits from its parent, or else
// CacheKey of its ID.
func sessionCacheKey(s *record.Record) string {
	if key, ok := s.Get(metaCacheKey); ok && key != "" {
		return key
	}
	return CacheKey(s.ID())
}
