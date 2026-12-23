package core

import (
	"math"

	"github.com/jinhuang712/gotato/models"
)

// SessionOption configures a Session built by NewSession.
type SessionOption func(*sessionConfig) error

// single is a SessionOption that a Session takes once: set puts its value in the
// config, and refuses one it cannot take.
func single(option string, set func(*sessionConfig) error) SessionOption {
	return func(c *sessionConfig) error {
		if err := c.once(option); err != nil {
			return err
		}
		return set(c)
	}
}

// withFeed has the Session publish its Events to feed instead of a Feed of
// its own, so the host that built it, such as a host.Runner, can offer
// the Session's stream across Runs. The host owns the Feed and closes it; it
// also sets the Feed's source, which is where a subscriber that falls behind
// catches up. The Feed has one sender of stored Events: when the Transcript is
// a Journal, it is the host's, a store.Writer whose publisher is this Feed, and
// the Session sends only its deltas; otherwise the Session numbers its Events
// and sends them all.
func withFeed(feed *Feed) SessionOption {
	return single("WithFeed", func(c *sessionConfig) error {
		if feed == nil {
			return runtimeError(models.CodeInvalidArgument, "WithFeed", "feed is nil", nil)
		}
		c.feed = feed
		return nil
	})
}

// withRequestID sets the caller's identifier of the request that makes the
// Session run. Every RunStarted of the Session carries it. The runtime records
// it and does nothing else with it: it does not look for a repeated one.
func withRequestID(id string) SessionOption {
	return single("WithRequestID", func(c *sessionConfig) error {
		c.requestID = id
		return nil
	})
}

// withRunStart calls fn on the Session's goroutine with each Run's ID, as the
// Run starts and before its first Event. fn must not block. A host uses it
// to find the Run it started.
func withRunStart(fn func(models.RunID)) SessionOption {
	return single("WithRunStart", func(c *sessionConfig) error {
		if fn == nil {
			return runtimeError(models.CodeInvalidArgument, "WithRunStart", "fn is nil", nil)
		}
		c.onRunStart = fn
		return nil
	})
}

// withInbox gives the Session the inbox of its host in place of one of its own.
// When a Run completes or fails, the messages still queued stay in it instead of
// being dropped, with the keys that hold the Run, for the Run that follows: the
// host gives the same inbox to the Session of that one. A Run that is canceled,
// or ends on its deadline, still drops them. A message a failed Run took and did
// not commit counts as still queued, and stays too. The host calls fillInbox
// before the Run and settleInbox after it: Close leaves the inbox alone.
func withInbox(given hostInbox) SessionOption {
	return single("WithInbox", func(c *sessionConfig) error {
		own, ok := given.(*inbox)
		if !ok {
			return runtimeError(models.CodeInvalidArgument, "WithInbox", "the inbox is not one of this package", nil)
		}
		c.inbox = own
		return nil
	})
}

// withDeferToolSets skips ToolSet resolution during NewSession so the first Run
// resolves ToolSets inside executeRun after admission.
func withDeferToolSets() SessionOption {
	return single("WithDeferToolSets", func(c *sessionConfig) error {
		c.deferToolSets = true
		return nil
	})
}

// WithModel sets the Model the Session calls. NewSession fails when none is
// set.
func WithModel(model models.Model) SessionOption {
	return single("WithModel", func(c *sessionConfig) error {
		if model == nil {
			return runtimeError(models.CodeInvalidArgument, "WithModel", "model is nil", nil)
		}
		c.model = model
		return nil
	})
}

// WithInstruction sets the system instructions the Session sends with every
// model call, before the ContextBuilder sees them.
func WithInstruction(instruction string) SessionOption {
	return single("WithInstruction", func(c *sessionConfig) error {
		c.instruction = instruction
		return nil
	})
}

// WithSampling sets the sampling and reasoning hints the Session sends on
// every model call. Each field it sets overrides the Model's default
// (Model.Config().Sampling) in ModelRequest.Sampling, and a field it leaves
// unset keeps the default. Provider adapters map the fields they support.
func WithSampling(options models.Sampling) SessionOption {
	return single("WithSampling", func(c *sessionConfig) error {
		if options.Temperature != nil {
			temperature := *options.Temperature
			// NaN fails the first comparison; negative and infinite are out of range.
			// [CONTRACT] a NaN, infinite or negative temperature is not a sampling value a provider accepts.
			if !(temperature >= 0) || math.IsInf(temperature, 1) {
				return runtimeError(models.CodeInvalidArgument, "WithSampling", "temperature is not a finite number of at least 0", nil)
			}
			options.Temperature = &temperature
		}
		c.sampling = options
		return nil
	})
}

// WithCacheKey sets the ModelRequest.CacheKey the Session sends on every model
// call: a stable value for one conversation, such as a hash of its Session ID,
// so the provider serves its Turns from one prompt cache. It never changes the
// prompt.
func WithCacheKey(key string) SessionOption {
	return single("WithCacheKey", func(c *sessionConfig) error {
		c.cacheKey = key
		return nil
	})
}

// WithMaxEffect caps the Effect of the Tools the Session offers. A Tool above
// the cap, including one in a ToolSet, is never found by pick, never run by
// call and never shown to the Model, and a call to it fails with a result that
// says the Tool exists but this Session does not allow it. A Tool that declares
// no Effect ranks as ToolEffectDestructive, so any lower cap hides it.
// ToolEffectUnspecified means no cap, which is the default.
func WithMaxEffect(effect models.ToolEffect) SessionOption {
	return single("WithMaxEffect", func(c *sessionConfig) error {
		if !effect.Valid() {
			return runtimeError(models.CodeInvalidArgument, "WithMaxEffect", "unknown Effect "+string(effect), nil)
		}
		c.maxEffect = effect
		return nil
	})
}

// WithTools adds Tools the Model can call from the first Turn. It fails with
// CodeInvalidArgument when a Tool is nil. Tools from a ToolSet or a ToolSource
// are added by their own options. A Tool's ID and Name cannot be pick or call,
// or start with the name of an installed ToolSet and a dot: that namespace is
// the ToolSet's, and NewSession refuses the Tool with CodeInvalidArgument.
func WithTools(tools ...models.Tool) SessionOption {
	return func(c *sessionConfig) error {
		for _, tool := range tools {
			if tool == nil {
				return runtimeError(models.CodeInvalidArgument, "WithTools", "tool is nil", nil)
			}
		}
		c.tools = append(c.tools, tools...)
		return nil
	}
}

// WithLimits sets the Session's Limits; a zero field keeps its default. A
// negative ModelCallDeadline or ToolCallDeadline means no deadline.
func WithLimits(limits Limits) SessionOption {
	return single("WithLimits", func(c *sessionConfig) error {
		c.limits = limits
		return nil
	})
}

// WithContextBuilder selects the strategy that turns the Transcript into the
// Model's Context for each Turn. The default is FullHistoryContext.
func WithContextBuilder(builder ContextBuilder) SessionOption {
	return single("WithContextBuilder", func(c *sessionConfig) error {
		if builder == nil {
			return runtimeError(models.CodeInvalidArgument, "WithContextBuilder", "builder is nil", nil)
		}
		c.contextBuilder = builder
		return nil
	})
}

// WithExtension installs one Extension. A value may implement several
// Extension interfaces; it is installed into each of them. The resulting
// order is immutable for the Session lifetime. It fails with
// CodeInvalidArgument when the value implements no Extension interface, or has
// a method named like a hook (Transform, Convert, Before, After, Stop,
// PrepareTurn, Advisory) whose signature does not match it.
func WithExtension(extension any) SessionOption {
	return func(c *sessionConfig) error {
		if extension == nil {
			return runtimeError(models.CodeInvalidArgument, "WithExtension", "extension is nil", nil)
		}
		if err := checkExtensionMethods(extension); err != nil {
			return err
		}
		if !c.extensions.install(extension) {
			return runtimeError(models.CodeInvalidArgument, "WithExtension", "value implements no Extension interface", nil)
		}
		return nil
	}
}

// WithToolSet installs a ToolSet whose catalog entry lists its description and
// all its Tool names. The Model finds the Tools it needs with pick and runs
// them with call.
func WithToolSet(set models.ToolSet) SessionOption {
	return installToolSet("WithToolSet", set, modeListed)
}

// WithFoldedToolSet installs a ToolSet whose catalog entry shows only its
// description and a count of its Tools. The Model lists them by giving pick the
// ToolSet's name.
func WithFoldedToolSet(set models.ToolSet) SessionOption {
	return installToolSet("WithFoldedToolSet", set, modeFolded)
}

// WithActiveToolSet installs a ToolSet whose Tools are visible always, as if
// they were base Tools. They are never in the catalog.
func WithActiveToolSet(set models.ToolSet) SessionOption {
	return installToolSet("WithActiveToolSet", set, modeActive)
}

// installToolSet is the option named option, which installs set in mode.
func installToolSet(option string, set models.ToolSet, mode installMode) SessionOption {
	return func(c *sessionConfig) error {
		if set == nil {
			return runtimeError(models.CodeInvalidArgument, option, "ToolSet is nil", nil)
		}
		c.toolSets = append(c.toolSets, toolSetConfig{set: set, mode: mode})
		return nil
	}
}

// WithToolFilter has the Session ask keep for the qualified ID of every Tool of
// a ToolSet before it indexes, lists or offers it. A Tool keep refuses is never
// found by pick and never run by call, so a Session can switch a Tool off and
// the Model cannot search its way past it. keep is asked when the Tools are
// resolved, with no lock held: at NewSession, at the start of every Run, and at
// every Turn of a Session with a ToolSource. It must be quick and safe to call
// from several goroutines. A keep that panics fails NewSession or the Run with
// CodeExtensionFailure.
func WithToolFilter(keep func(toolID string) bool) SessionOption {
	return single("WithToolFilter", func(c *sessionConfig) error {
		if keep == nil {
			return runtimeError(models.CodeInvalidArgument, "WithToolFilter", "keep is nil", nil)
		}
		c.toolFilter = keep
		return nil
	})
}

// WithToolSource installs a dynamic Tool source.
func WithToolSource(source ToolSource) SessionOption {
	return func(c *sessionConfig) error {
		if source == nil {
			return runtimeError(models.CodeInvalidArgument, "WithToolSource", "source is nil", nil)
		}
		c.toolSources = append(c.toolSources, source)
		return nil
	}
}

// WithPickSource installs a ToolSource whose Tools a request never declares: the
// Model finds them with pick and runs them with call. They may come, go and
// change between Turns, and the Tool list of a request stays the same bytes.
// The program that installs one tells the Model what it holds.
func WithPickSource(source ToolSource) SessionOption {
	return func(c *sessionConfig) error {
		if source == nil {
			return runtimeError(models.CodeInvalidArgument, "WithPickSource", "source is nil", nil)
		}
		c.pickSources = append(c.pickSources, source)
		return nil
	}
}

// WithToolSearcher replaces the built-in BM25 search of pick.
func WithToolSearcher(searcher ToolSearcher) SessionOption {
	return single("WithToolSearcher", func(c *sessionConfig) error {
		if searcher == nil {
			return runtimeError(models.CodeInvalidArgument, "WithToolSearcher", "ToolSearcher is nil", nil)
		}
		c.toolSearcher = searcher
		return nil
	})
}

// WithReadBack installs the ReadBack that gives the Session its read tools and
// its page size, and turns the spill of large Tool Results on. NewSession fails
// with CodeInvalidArgument when its PageBytes is below 1 or it panics. Its
// Tools are asked with every other ToolSource, so a Tool ID it shares with
// another fails the Session whole.
func WithReadBack(readBack ReadBack) SessionOption {
	return single("WithReadBack", func(c *sessionConfig) error {
		if readBack == nil {
			return runtimeError(models.CodeInvalidArgument, "WithReadBack", "ReadBack is nil", nil)
		}
		c.readBack = readBack
		return nil
	})
}

// WithTranscript makes the Session commit to an external Transcript, such as
// the record.Record it is loaded from, instead of a private in-memory one.
//
// A Transcript declares what it can do in Capabilities (the ID the Session
// takes, a Journal that stores and numbers Events, whether they are durable,
// whether a large Tool Result is spilled, an EventSource a Subscription catches
// up from). A wrapper that embeds the concrete type forwards it; any other
// writes the declaration in code, so one that forgets a capability says so.
// NewSession refuses a Transcript that declares Durable without a Journal and
// Events. A Session whose Transcript has no Journal stores nothing and numbers
// its Events in memory (host.Runner does this on purpose for a Run that is not
// saved).
func WithTranscript(transcript Transcript) SessionOption {
	return single("WithTranscript", func(c *sessionConfig) error {
		if transcript == nil {
			return runtimeError(models.CodeInvalidArgument, "WithTranscript", "transcript is nil", nil)
		}
		c.transcript = transcript
		return nil
	})
}
