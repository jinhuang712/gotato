package window

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sizesEvery is how often the window asks at most, as Runs end, for a
// suggested size: it changes only after many requests.
const sizesEvery = time.Hour

// compactSizes is the size past which each model's conversations are
// compacted, as the Daemon last said, with the sizes it suggests.
type compactSizes struct {
	now    clock
	prefs  *preferences
	convs  *conversations
	picker *modelPicker

	ceilings *mirror[contract.SoftCeilings]
	// asked is when the Daemon was last asked to suggest. suggest says that the
	// next question may ask for that, which has the Daemon read the stored
	// conversations.
	asked   time.Time
	suggest bool
	// wanted says that something of the window shows sizes, which then follow the
	// catalog.
	wanted bool
}

func newCompactSizes(d *daemon, now clock, prefs *preferences, convs *conversations, picker *modelPicker) *compactSizes {
	c := &compactSizes{now: now, prefs: prefs, convs: convs, picker: picker}
	// [LIMITATION] sizes that could not be read stay as they were, and are asked for again later: nobody waits for them.
	c.ceilings = newMirror(d, c.question, func(error) {})
	return c
}

// question asks for the sizes, and for the ones the Daemon suggests unless the
// person turned that off.
func (c *compactSizes) question() daemonCall[contract.SoftCeilings] {
	if c.suggest && c.prefs.Peek().SuggestSize {
		c.asked = c.now()
		return Backend.SuggestSoftCeilings
	}
	return Backend.SoftCeilings
}

// follow asks for the sizes as a Run of the open conversation ends, while
// the person lets the window suggest one. It asks nothing as the window opens,
// since the Daemon reads the stored conversations to answer.
func (c *compactSizes) follow() {
	opened := c.now()
	// The end is read by its time: a short Run may start and end before the window looks.
	ended := func() time.Time {
		if cv := c.convs.current(); cv != nil {
			return cv.state().Run().EndedAt
		}
		return time.Time{}
	}
	ui.Watch(ended, func(at, _ time.Time) {
		if at.After(opened) && c.prefs.Peek().SuggestSize && c.now().Sub(c.asked) >= sizesEvery {
			c.load()
		}
	})
}

// load asks the Daemon for the sizes, and may ask for suggestions.
func (c *compactSizes) load() {
	c.wanted, c.suggest = true, true
	c.ceilings.reload()
}

// catalogRead asks for the sizes of the models that the catalog now holds. It
// asks for suggestions as the question before it did, so that one that shows
// stays.
func (c *compactSizes) catalogRead() {
	if c.wanted {
		c.ceilings.reload()
	}
}

// look asks for the sizes in force when the Daemon never said them.
func (c *compactSizes) look() {
	c.wanted = true
	if c.ceilings.words.Peek() == 0 && !c.ceilings.reading.waits() {
		c.ceilings.reload()
	}
}

// sizeFailed says that the Daemon refused a size.
const sizeFailed = "The size could not be changed"

// set states the size of a model, or gives it its default back with 0. answered
// takes how it went to the form that asked.
func (c *compactSizes) set(model string, tokens int, answered func(err error)) {
	c.wanted, c.suggest = true, true
	c.ceilings.change(change[contract.SoftCeilings]{key: model, show: func(said contract.SoftCeilings) contract.SoftCeilings {
		return withSize(said, model, tokens)
	}, send: func(daemon Backend, ctx context.Context) error {
		return daemon.SetSoftCeiling(ctx, contract.SetSoftCeiling{Model: model, Tokens: tokens})
	}}, func(err error) {
		if err == nil {
			c.convs.settingsChanged(func(cv *conversation) bool {
				info, ok := c.convs.session(cv.id)
				return ok && info.Model == model
			})
		}
		answered(err)
	})
}

// withSize is said with the size of a model as the person states it, which gets
// no suggestion, or with its default for 0, whose size the Daemon says.
func withSize(said contract.SoftCeilings, model string, tokens int) contract.SoftCeilings {
	said.Models = slices.Clone(said.Models)
	for i := range said.Models {
		if size := &said.Models[i]; size.Model == model {
			size.Stated = tokens > 0
			if size.Stated {
				size.Tokens, size.Suggested = tokens, nil
			}
		}
	}
	return said
}

// of is the size past which a model's conversations compact, as the
// Daemon last said, and whether it said one. A binding that calls it
// follows the sizes and the catalog.
func (c *compactSizes) of(id string) (contract.SoftCeiling, bool) {
	if m, ok := c.picker.catalog.info(id); ok {
		id = m.ID
	}
	for _, size := range c.ceilings.Get().Models {
		if size.Model == id {
			return size, true
		}
	}
	return contract.SoftCeiling{}, false
}

// hinted is the size to suggest over the composer: the one suggested for
// the model in use, in an open conversation at rest, unless the person turned
// suggestions off or put this model's away. A binding that calls it follows
// all of these.
func (c *compactSizes) hinted() (contract.SoftCeiling, bool) {
	prefs := c.prefs.Get()
	if c.convs.current() == nil || c.convs.running() || !prefs.SuggestSize {
		return contract.SoftCeiling{}, false
	}
	size, _ := c.of(c.picker.model())
	if size.Suggested == nil || slices.Contains(prefs.SizesPutAway, size.Model) {
		return contract.SoftCeiling{}, false
	}
	return size, true
}

// putAway keeps the model's suggestion from showing over the composer
// again. Settings still shows it.
func (c *compactSizes) putAway(model string) {
	c.prefs.change(func(p *Prefs) {
		if !slices.Contains(p.SizesPutAway, model) {
			p.SizesPutAway = append(p.SizesPutAway, model)
		}
	})
}

// suggestShort is the note of Suggest sizes in the Models page's menu: how
// many compactions a suggestion still waits for, or nothing once there are
// enough.
func (c *compactSizes) suggestShort() string {
	sizes := c.ceilings.Peek()
	if sizes.Compactions >= sizes.NeedsCompactions {
		return ""
	}
	return outOf{sizes.Compactions, sizes.NeedsCompactions}.words() + " compactions"
}
