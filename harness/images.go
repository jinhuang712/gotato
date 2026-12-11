package harness

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// imagesAsLines is the MessageConverter of an Agent whose model takes no
// images: each image of the Context reaches the model as one line of text
// with the image's path. The Record keeps the image, so a model that takes
// images sees it again. The line of an image is the same in every request,
// so only the first request after a change of model misses the cache.
type imagesAsLines struct{}

// imageNotShown ends the line of an image.
const imageNotShown = ", not shown: this model takes no images]"

// imagesAsLines is a MessageConverter, which the compiler checks here.
var _ core.MessageConverter = imagesAsLines{}

// extensionsFor returns the Extensions of an Agent on a model of facts:
// imagesAsLines for a model that takes no images.
func extensionsFor(facts models.ModelFacts) []any {
	if facts.Images {
		return nil
	}
	return []any{imagesAsLines{}}
}

// Convert returns messages with every image turned into its line. It changes
// copies, never the Messages it was given.
func (imagesAsLines) Convert(_ context.Context, messages []models.Message) ([]models.Message, error) {
	out, copied := messages, false
	for i, m := range messages {
		legacyImage := m.ToolResult != nil && hasImage(m.ToolResult.Content)
		if !hasImage(m.Parts) && !legacyImage {
			continue
		}
		if !copied {
			out, copied = slices.Clone(messages), true
		}
		var path string
		if m.ToolResult != nil {
			path = m.ToolResult.Metadata[contract.MetaPath]
		}
		m.Parts = imageLines(m.Parts, path)
		if legacyImage {
			result := *m.ToolResult
			result.Content = imageLines(result.Content, path)
			m.ToolResult = &result
		}
		out[i] = m
	}
	return out, nil
}

// hasImage reports whether parts hold an image.
func hasImage(parts []models.ContentPart) bool {
	return slices.ContainsFunc(parts, func(p models.ContentPart) bool { return p.Kind == models.ContentKindImage })
}

// imageLines returns a copy of parts with each image turned into a line of
// text that names it, by path or by the name the part carries.
func imageLines(parts []models.ContentPart, path string) []models.ContentPart {
	out := slices.Clone(parts)
	for i, p := range out {
		if p.Kind != models.ContentKindImage {
			continue
		}
		name := path
		if name == "" {
			name = p.Metadata["name"]
		}
		if name != "" {
			name = ": " + name
		}
		out[i] = models.ContentPart{Kind: models.ContentKindText, Text: "[image" + name + imageNotShown}
	}
	return out
}
