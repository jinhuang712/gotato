package main

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/models/catalog"
	"github.com/jinhuang712/gotato/models/provider"
)

// allWires are the wires a model is spoken to in, in the order changed
// plays them.
var allWires = []catalog.Wire{catalog.WireAnthropicMessages, catalog.WireResponses, catalog.WireChatCompletions, catalog.WireGemini}

// wireSuite is the suite a touched wire plays: the smallest set of tasks
// that sends a request, a tool call and a reply over it.
const wireSuite = "smoke"

// wireDirs are the folders, from the repository's root, whose code a wire
// runs through; only the files directly in one count, since a folder inside
// holds test tools.
var wireDirs = []string{"models/wire/", "models/provider/", "harness/accounts/"}

// wireTrigger is a set of files and the one wire a change of one of them
// touches.
type wireTrigger struct {
	// prefixes are prefixes of a file's path from the repository's root.
	prefixes []string
	wire     catalog.Wire
}

// wireTriggers are the files that belong to one wire, those of the sign-in with
// ChatGPT among them, whose plan speaks Responses. A file of wireDirs that none
// names is code every wire runs through.
var wireTriggers = []wireTrigger{
	{[]string{"models/wire/anthropic"}, catalog.WireAnthropicMessages},
	{
		[]string{"models/wire/responses", "harness/accounts/openai.go", "harness/accounts/attempt.go", "harness/accounts/signin", "harness/accounts/idtoken.go"},
		catalog.WireResponses,
	},
	{[]string{"models/wire/chat"}, catalog.WireChatCompletions},
	{[]string{"models/wire/gemini"}, catalog.WireGemini},
}

// wiresOf is the wires a change of file touches: none for what is no code of
// a wire, one for a file that belongs to a wire, and every wire for any other
// code of wireDirs.
func wiresOf(file string) []catalog.Wire {
	dir, name := path.Split(file)
	// [CONTRACT] the key of a prompt cache is the Context's concern and plays the suite of the Context, not a wire's.
	if !slices.Contains(wireDirs, dir) || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "cachekey") {
		return nil
	}
	for _, t := range wireTriggers {
		if slices.ContainsFunc(t.prefixes, func(p string) bool { return strings.HasPrefix(file, p) }) {
			return []catalog.Wire{t.wire}
		}
	}
	return allWires
}

// addWires adds the wires a change of file touches to the choice, and
// reports whether it touches any.
func (c *choice) addWires(file string) bool {
	wires := wiresOf(file)
	for _, w := range wires {
		if !slices.Contains(c.wires, w) {
			c.wires = append(c.wires, w)
		}
	}
	return len(wires) > 0
}

// wireOfModel is the wire of "<provider>/<model>": the model's own, or else
// its provider's. The provider chatgpt is not in the catalog and is on the
// Responses wire, and takes any model name.
func wireOfModel(cat catalog.Catalog, model string) (catalog.Wire, error) {
	id, name, ok := strings.Cut(model, "/")
	if !ok || id == "" || name == "" {
		return "", fmt.Errorf("%q is not a <provider>/<model>", model)
	}
	p, inCatalog := cat.Providers[id]
	switch {
	case inCatalog:
		m, ok := p.Models[name]
		if !ok {
			return "", fmt.Errorf("the provider %s has no model %s in the catalog", id, name)
		}
		if m.Wire != "" {
			return m.Wire, nil
		}
		return p.Wire, nil
	case id == provider.ChatGPT:
		return catalog.WireResponses, nil
	}
	return "", fmt.Errorf("no provider %s is in the catalog", id)
}

// parseOn reads an --on, "<wire>=<provider>/<model>", and refuses a model
// whose provider is on another wire than the one it is named for.
func parseOn(cat catalog.Catalog, value string) (catalog.Wire, string, error) {
	name, model, ok := strings.Cut(value, "=")
	w := catalog.Wire(name)
	if !ok || !w.Known() {
		return "", "", fmt.Errorf("--on %q: want <wire>=<provider>/<model>, the wire one of %s", value, wireNames())
	}
	got, err := wireOfModel(cat, model)
	if err != nil {
		return "", "", fmt.Errorf("--on %q: %w", value, err)
	}
	if got != w {
		return "", "", fmt.Errorf("--on %q: %s is on the wire %s, not %s", value, model, got, w)
	}
	return w, model, nil
}

// wireNames is the names of allWires, joined.
func wireNames() string {
	names := make([]string, len(allWires))
	for i, w := range allWires {
		names[i] = string(w)
	}
	return strings.Join(names, ", ")
}

// play is what changed plays on one model: the trials of tasks, on the base
// and on the change.
type play struct {
	// wire is the wire the play is for; empty is the play of the tasks the
	// triggers choose, on the baseline's model.
	wire  catalog.Wire
	model string
	tasks []task.Task
	// rates are the model's prices; nil is a model the catalog gives none,
	// which does not play.
	rates *catalog.Rates
}

// runName is the name of the play's folder and its recorded file on a side:
// the wire is in it, but for the play on the baseline's model.
func (pl play) runName(stamp, side string) string {
	if pl.wire == "" {
		return stamp + "-" + side
	}
	return stamp + "-" + string(pl.wire) + "-" + side
}

// label says what the play is, for the lines that print its plan and its
// result.
func (pl play) label() string {
	if pl.wire == "" {
		return "on the baseline's model " + pl.model
	}
	return "on " + string(pl.wire) + " with " + pl.model
}

// ratesOrNone returns the catalog's rates of a "<provider>/<model>", or nil
// when it gives none. A model of a ChatGPT plan takes the rates of the OpenAI
// model of its name, so its cost reads as the API would charge it, though the
// plan pays.
func ratesOrNone(cat catalog.Catalog, model string) *catalog.Rates {
	id, name, _ := strings.Cut(model, "/")
	if id == provider.ChatGPT {
		id = openAIProvider
	}
	return cat.Providers[id].Models[name].Rates
}

// openAIProvider is the catalog's id of OpenAI, whose models a ChatGPT plan
// runs.
const openAIProvider = "openai"

// notPlayed is the line for a touched wire that has no model.
func notPlayed(w catalog.Wire) string {
	return fmt.Sprintf("%s: not played, no model of this wire; name one with --on %s=<provider>/<model>", w, w)
}

// wirePlays is the play of each touched wire that has a model: the one --on
// names, or else the baseline's model when it is on that wire. A touched wire
// with neither is returned as a line saying it is not played, which is no
// failure.
func wirePlays(cat catalog.Catalog, wires []catalog.Wire, on map[catalog.Wire]string, baseModel string, tasks []task.Task) (plays []play, skipped []string) {
	baseWire, _ := wireOfModel(cat, baseModel)
	for _, w := range allWires {
		if !slices.Contains(wires, w) {
			continue
		}
		model, named := on[w]
		if !named && w == baseWire {
			model = baseModel
		}
		if model == "" {
			skipped = append(skipped, notPlayed(w))
			continue
		}
		plays = append(plays, play{wire: w, model: model, tasks: tasks, rates: ratesOrNone(cat, model)})
	}
	return plays, skipped
}
