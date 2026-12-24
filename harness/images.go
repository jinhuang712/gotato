package harness

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture"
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

var _ core.MessageConverter = imagesAsLines{}

// fittedPictures makes each image of a Tool Result one that a model held to
// limits takes, whoever brings it: view, a tool of an MCP server, or one of the
// program's.
type fittedPictures struct{ limits picture.Limits }

var (
	_ core.PostToolUse       = fittedPictures{}
	_ core.AdvisoryExtension = fittedPictures{}
)

// Advisory implements core.AdvisoryExtension: an image that cannot be fitted is
// no reason to end a Run.
func (fittedPictures) Advisory() bool { return true }

// After fits the images of result, which the runtime keeps in one Message. One
// that cannot be made to fit becomes a line of text that says why.
func (f fittedPictures) After(_ context.Context, result models.ToolResult) (models.ToolResult, error) {
	var images, sizes []int
	for i, p := range result.Content {
		if p.Kind == models.ContentKindImage {
			images, sizes = append(images, i), append(sizes, len(p.Data))
		}
	}
	picture.Share(f.limits.Bytes, sizes, func(i, share int) (used int) {
		p := &result.Content[images[i]]
		*p = f.fitted(*p, share)
		return len(p.Data)
	})
	return result, nil
}

// fitted is the image p in at most share bytes, or the line that stands for it.
func (f fittedPictures) fitted(p models.ContentPart, share int) models.ContentPart {
	limits := f.limits
	limits.Bytes = share
	data, mime, err := picture.FitTo(limits, p.Data)
	if err != nil {
		return models.ContentPart{Kind: models.ContentKindText, Text: "[image not shown: " + err.Error() + "]", Metadata: p.Metadata}
	}
	p.Data, p.MIMEType = data, mime
	return p
}

// extensionsFor returns the Extensions of an Agent on a model of facts:
// fittedPictures, and imagesAsLines for a model that takes no images.
func extensionsFor(facts models.ModelFacts) []any {
	out := []any{fittedPictures{limits: picture.LimitsOf(facts.ImageEdgePixels, facts.ImagePixels)}}
	if !facts.Images {
		out = append(out, imagesAsLines{})
	}
	return out
}

// Convert returns messages with every image turned into its line. It changes
// copies, never the Messages it was given.
func (imagesAsLines) Convert(_ context.Context, messages []models.Message) ([]models.Message, error) {
	out, copied := messages, false
	for i, m := range messages {
		inResult := m.ToolResult != nil && hasImage(m.ToolResult.Content)
		if !hasImage(m.Parts) && !inResult {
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
		if inResult {
			result := *m.ToolResult
			result.Content = imageLines(result.Content, path)
			m.ToolResult = &result
		}
		out[i] = m
	}
	return out, nil
}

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
