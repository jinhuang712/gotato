package core

import "github.com/jinhuang712/gotato/models"

// sessionConfig is what the SessionOptions collect for NewSession.
type sessionConfig struct {
	model          models.Model
	instruction    string
	tools          []models.Tool
	toolSets       []toolSetConfig
	deferToolSets  bool
	toolSources    []ToolSource
	pickSources    []ToolSource
	readBack       ReadBack
	toolFilter     func(string) bool
	toolSearcher   ToolSearcher
	extensions     extensionSet
	limits         Limits
	transcript     Transcript
	contextBuilder ContextBuilder
	sampling       models.Sampling
	cacheKey       string
	maxEffect      models.ToolEffect
	feed           *Feed
	onRunStart     func(models.RunID)
	handoff        bool
	requestID      string
	// given holds the single-valued options already applied, so one given twice
	// is refused (once).
	given map[string]bool
}

// once records that a single-valued option was given, and refuses it the second
// time: a Session has one value of it, and the later one would otherwise
// replace the earlier in silence.
func (c *sessionConfig) once(option string) error {
	if c.given[option] {
		return runtimeError(models.CodeInvalidArgument, option, option+" was given twice; a Session has one", nil)
	}
	if c.given == nil {
		c.given = map[string]bool{}
	}
	c.given[option] = true
	return nil
}

// apply runs each SessionOption on c in order, skipping nil ones, and stops at
// the first that fails.
func (c *sessionConfig) apply(options []SessionOption) error {
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(c); err != nil {
			return err
		}
	}
	return nil
}

// overModelSampling lays c's Sampling over the Model's own defaults.
func (c *sessionConfig) overModelSampling() error {
	// The Model's own sampling defaults sit under what WithSampling sets, so
	// every request carries the whole of it.
	config, err := hostValue("Model.Config", c.model.Config)
	if err != nil {
		return runtimeError(models.CodeInvalidArgument, "NewSession", "the Model's Config failed", err)
	}
	c.sampling = samplingOver(c.sampling, config.Sampling)
	return nil
}

// transcriptCapabilities gives c a memory Transcript when it has none, and
// returns what the Transcript declares it can do once they pass the check.
func (c *sessionConfig) transcriptCapabilities() (Capabilities, error) {
	if c.transcript == nil {
		c.transcript = &memoryTranscript{}
	}
	// The Transcript declares what it can do; one that stores must declare
	// every part a store needs, or it is refused here and not weeks later.
	caps, err := hostValue("Transcript.Capabilities", c.transcript.Capabilities)
	if err != nil {
		return Capabilities{}, runtimeError(models.CodeInvalidArgument, "NewSession", "the Transcript's Capabilities failed", err)
	}
	if err := caps.check(); err != nil {
		return Capabilities{}, err
	}
	return caps, nil
}

// installReadBack adds the ReadBack to the ToolSources and returns the page
// size it owns, 0 when none is installed.
func (c *sessionConfig) installReadBack() (int, error) {
	if c.readBack == nil {
		return 0, nil
	}
	page, err := hostValue("ReadBack.PageBytes", c.readBack.PageBytes)
	if err != nil {
		return 0, runtimeError(models.CodeInvalidArgument, "WithReadBack", "ReadBack.PageBytes failed", err)
	}
	if page < 1 {
		return 0, runtimeError(models.CodeInvalidArgument, "WithReadBack", "ReadBack.PageBytes is below 1", nil)
	}
	c.toolSources = append(c.toolSources, c.readBack)
	return page, nil
}
