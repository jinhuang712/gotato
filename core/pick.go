package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/models"
)

// Fixed counts of one search: the definitions of the best matches are returned,
// and the next ones are listed by name. They are not settings.
const (
	pickDefinitionCount = 3
	pickListCount       = 5
)

// pickText opens the description of pick; the ToolSets behind it follow.
const pickText = "Find tools beside the ones in your list, and read their definitions. " +
	"Give words of what you need, an exact name, or the name of a group to list its tools. Run what you find with call."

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
	return func(c *sessionConfig) error {
		if err := c.once("WithToolSearcher"); err != nil {
			return err
		}
		if searcher == nil {
			return runtimeError(models.CodeInvalidArgument, "WithToolSearcher", "ToolSearcher is nil", nil)
		}
		c.toolSearcher = searcher
		return nil
	}
}

// pickTool is the Tool the Model finds other Tools with.
type pickTool struct {
	registry    *toolRegistry
	description string
}

func (t *pickTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID: models.PickToolName, Name: models.PickToolName, Description: t.description,
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"query":{"type":"string","description":"Words of what you need, an exact name, or the name of a group"}},"required":["query"]}`),
		// It only reads, and the Tools it finds pass the Effect cap like any other, so it stays visible under every cap.
		Effect: models.ToolEffectRead,
	}
}

func (t *pickTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(use.Arguments, &input); err != nil {
		return models.ToolResult{}, runtimeError(models.CodeToolArgumentFailure, models.PickToolName, "cannot decode the arguments of pick", err)
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return models.ToolResult{}, runtimeError(models.CodeToolArgumentFailure, models.PickToolName, "query is empty", nil)
	}
	found, named := t.registry.named(query)
	if !named {
		ranked, err := t.registry.rank(ctx, query)
		if err != nil {
			return models.ToolResult{}, err
		}
		found = matchesText(query, ranked)
	}
	return models.ToolResult{
		Status:  models.ToolResultStatusOK,
		Content: []models.ContentPart{{Kind: models.ContentKindText, Text: found}},
	}, nil
}

// named answers a query that is made of names: the definitions of Tools behind
// call, the Tools the request declares, a ToolSet that is unavailable now, or a
// group, which is what comes before the first dot of an ID. ok is false for a
// query of words.
func (r *toolRegistry) named(query string) (found string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if found, ok := r.toolsNamed(query); ok {
		return found, true
	}
	if set := r.unavailableSetLocked(query + "."); set == query {
		return set + " is unavailable now; try again in a later Run.", true
	}
	if set := r.unavailableSetLocked(query); set != "" {
		return query + " is in " + set + ", which is unavailable now; try again in a later Run.", true
	}
	return r.groupText(query)
}

// toolsNamed answers a query in which every word names a Tool: the definitions
// of those behind call, then which the request declares already. The caller
// holds mu.
func (r *toolRegistry) toolsNamed(query string) (found string, ok bool) {
	names := strings.FieldsFunc(query, func(c rune) bool { return c == ',' || unicode.IsSpace(c) })
	specs := make([]models.ToolSpec, 0, len(names))
	var declared []string
	for _, name := range names {
		if entry, reached := r.reached[name]; reached {
			specs = append(specs, entry.spec)
		} else if entry, listed := r.byQualified[name]; listed {
			declared = append(declared, entry.spec.ID)
		}
	}
	if len(names) == 0 || len(specs)+len(declared) != len(names) {
		return "", false
	}
	var lines []string
	if len(specs) > 0 {
		lines = append(lines, definitionsText(specs))
	}
	switch len(declared) {
	case 0:
	case 1:
		lines = append(lines, declared[0]+" is in your list of tools: call it by its name.")
	default:
		lines = append(lines, strings.Join(declared, ", ")+" are in your list of tools: call them by their names.")
	}
	return strings.Join(lines, "\n"), true
}

// groupText lists the Tools of the group name; ok is false when there is none.
func (r *toolRegistry) groupText(name string) (text string, ok bool) {
	var lines []string
	for _, spec := range r.reachedSpecs() {
		if strings.HasPrefix(spec.ID, name+".") {
			lines = append(lines, nameLine(spec))
		}
	}
	if len(lines) == 0 {
		return "", false
	}
	return fmt.Sprintf("%s has %d tools:\n%s", name, len(lines), strings.Join(lines, "\n")), true
}

// matchesText is the result of a search for query that ranked specs.
func matchesText(query string, ranked []models.ToolSpec) string {
	if len(ranked) == 0 {
		return "Nothing matches: " + query + "."
	}
	text := definitionsText(ranked[:min(len(ranked), pickDefinitionCount)])
	if rest := ranked[min(len(ranked), pickDefinitionCount):]; len(rest) > 0 {
		lines := make([]string, 0, pickListCount)
		for _, spec := range rest[:min(len(rest), pickListCount)] {
			lines = append(lines, nameLine(spec))
		}
		text += "\n\nMore matches, by name:\n" + strings.Join(lines, "\n")
	}
	return text
}

// definitionsText is the definitions of specs, one JSON object to a line.
func definitionsText(specs []models.ToolSpec) string {
	lines := make([]string, len(specs))
	for i, spec := range specs {
		lines[i] = ToolDefinition(spec)
	}
	return strings.Join(lines, "\n")
}

// ToolDefinition is the definition of a Tool behind call as the Model reads it:
// one JSON object with its name, description and parameters. pick returns
// definitions in this form, and a program that announces a Tool in a Notice
// writes the same.
func ToolDefinition(spec models.ToolSpec) string {
	definition := struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
	}{spec.ID, spec.Description, spec.InputSchema}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	// A schema is checked when its Tool enters the registry; one that is not JSON leaves the name and the description.
	if encoder.Encode(definition) != nil {
		return nameLine(spec)
	}
	return strings.TrimSpace(out.String())
}

// nameLine is a Tool's ID with the first line of its description.
func nameLine(spec models.ToolSpec) string {
	if first := firstLine(spec.Description); first != "" {
		return spec.ID + " — " + first
	}
	return spec.ID
}

func firstLine(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(first)
}

// rank asks the searcher about one query. A panic or an error is a failure of
// the call, which the Model reads as a failed Tool Result.
func (r *toolRegistry) rank(ctx context.Context, query string) ([]models.ToolSpec, error) {
	r.mu.Lock()
	candidates := cloneToolSpecs(r.reachedSpecs())
	r.mu.Unlock()
	if len(candidates) == 0 {
		return nil, nil
	}
	var ranked []string
	err := callHost("ToolSearcher", func() (failure error) {
		ranked, failure = r.searcher.Search(ctx, query, candidates)
		return failure
	})
	if err != nil {
		return nil, runtimeError(models.CodeExtensionFailure, models.PickToolName, PublicText(err, "ToolSearcher failed"), err)
	}
	return knownRanked(ranked, candidates), nil
}

// knownRanked is the candidates that ranked names, once each, in rank order.
func knownRanked(ranked []string, candidates []models.ToolSpec) []models.ToolSpec {
	known := make(map[string]models.ToolSpec, len(candidates))
	for _, spec := range candidates {
		known[spec.ID] = spec
	}
	out := make([]models.ToolSpec, 0, len(ranked))
	for _, id := range ranked {
		if spec, ok := known[id]; ok && !slices.ContainsFunc(out, func(s models.ToolSpec) bool { return s.ID == id }) {
			out = append(out, spec)
		}
	}
	return out
}
