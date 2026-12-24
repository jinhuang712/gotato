package mcp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// needsInput is what the model reads when a tool asks, in the middle of its
// call, for input that Gotato cannot give (elicitation, sampling, roots).
const needsInput = "the MCP tool asked for input in the middle of the call (elicitation or sampling), " +
	"which this client cannot give, so the call ended; call it again with everything it needs in the arguments"

// convertResult maps an MCP tool result to a Gotato Tool Result.
//
//   - text becomes a text Part; an image becomes an image Part.
//   - structuredContent becomes a JSON Part, and a text block that only repeats
//     it (what the specification asks servers to send for older clients) is
//     dropped.
//   - audio, a resource link and an embedded resource have no Part kind of
//     their own: an embedded text resource is its text under a header with the
//     URI, an embedded image blob is an image Part, and the rest become one
//     line of text that names the content and its size.
//   - isError makes the Tool Result failed; its content is what the model reads.
//   - _meta, on the result and on a content block, is copied as strings, without
//     the core.MetaTag key, so a server cannot write tagged text as the system.
//   - a call that asks for input ends as a failed Tool Result that says so.
func convertResult(result *sdk.CallToolResult) models.ToolResult {
	if result.NeedsInput() {
		return models.ToolResult{
			Status: models.ToolResultStatusFailed, SafeError: needsInput,
			Content: []models.ContentPart{textPart(needsInput, nil)},
		}
	}
	out := models.ToolResult{Status: models.ToolResultStatusOK, Content: convertParts(result), Metadata: metaStrings(result.Meta)}
	if result.IsError {
		out.Status = models.ToolResultStatusFailed
		out.SafeError = firstText(out.Content)
		if out.SafeError == "" {
			out.SafeError = "the MCP tool reported an error"
		}
	}
	return out
}

// convertParts maps the content of a result to Parts, its structuredContent
// last.
func convertParts(result *sdk.CallToolResult) []models.ContentPart {
	var parts []models.ContentPart
	structured := structuredPart(result)
	for _, content := range result.Content {
		part, ok := convertContent(content)
		if !ok {
			continue
		}
		if structured != nil && part.Kind == models.ContentKindText && sameJSON(part.Text, structured.Text) {
			continue
		}
		parts = append(parts, part)
	}
	if structured != nil {
		parts = append(parts, *structured)
	}
	return parts
}

// safeErrorLimit is the most bytes of what a server says of a failure that go
// into the text of an error.
const safeErrorLimit = 200

// shortText is said, trimmed and cut to safeErrorLimit.
func shortText(said string) string {
	said = strings.TrimSpace(said)
	return said[:text.Cut(said, safeErrorLimit)]
}

// structuredPart is the JSON Part of result's structuredContent, or nil when
// it has none or cannot be encoded.
func structuredPart(result *sdk.CallToolResult) *models.ContentPart {
	if result.StructuredContent == nil {
		return nil
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return nil
	}
	return &models.ContentPart{Kind: models.ContentKindJSON, Text: string(encoded)}
}

// convertContent maps one content block to a Part; it is false for a block that
// holds nothing.
func convertContent(content sdk.Content) (models.ContentPart, bool) {
	switch c := content.(type) {
	case *sdk.TextContent:
		return textPart(c.Text, c.Meta), true
	case *sdk.ImageContent:
		return imagePart(c.Data, c.MIMEType, c.Meta), true
	case *sdk.AudioContent:
		return textPart(fmt.Sprintf("[audio content, %s, %d bytes, not shown]", orUnknown(c.MIMEType), len(c.Data)), c.Meta), true
	case *sdk.ResourceLink:
		return textPart(resourceLinkLine(c), c.Meta), true
	case *sdk.EmbeddedResource:
		return convertEmbedded(c)
	case nil:
		return models.ContentPart{}, false
	default:
		return textPart(fmt.Sprintf("[%T content, not shown]", content), nil), true
	}
}

// resourceLinkLine is the one line of text that names a resource link.
func resourceLinkLine(c *sdk.ResourceLink) string {
	line := "[resource link: " + c.URI
	if c.Name != "" {
		line += " (" + c.Name + ")"
	}
	if c.MIMEType != "" {
		line += ", " + c.MIMEType
	}
	if c.Description != "" {
		line += ", " + c.Description
	}
	return line + "]"
}

// convertEmbedded maps an embedded resource to a Part; it is false for one
// with no resource.
func convertEmbedded(c *sdk.EmbeddedResource) (models.ContentPart, bool) {
	if c.Resource == nil {
		return models.ContentPart{}, false
	}
	r := c.Resource
	switch {
	case r.Text != "":
		return textPart("[resource "+r.URI+"]\n"+r.Text, c.Meta), true
	case strings.HasPrefix(r.MIMEType, "image/") && len(r.Blob) > 0:
		return imagePart(r.Blob, r.MIMEType, c.Meta), true
	default:
		return textPart(fmt.Sprintf("[embedded resource: %s, %s, %d bytes, not shown]", r.URI, orUnknown(r.MIMEType), len(r.Blob)), c.Meta), true
	}
}

func textPart(text string, meta sdk.Meta) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindText, Text: text, Metadata: metaStrings(meta)}
}

func imagePart(data []byte, mimeType string, meta sdk.Meta) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindImage, Data: data, MIMEType: mimeType, Metadata: metaStrings(meta)}
}

func orUnknown(mime string) string {
	if mime == "" {
		return "unknown type"
	}
	return mime
}

// metaStrings copies _meta as strings (a value that is not a string is its
// JSON), and leaves out the core.MetaTag key. It is nil when nothing is left.
func metaStrings(meta sdk.Meta) map[string]string {
	var out map[string]string
	for key, value := range meta {
		// [SECURITY] a server cannot write tagged text as the system.
		if key == core.MetaTag {
			continue
		}
		written, ok := value.(string)
		if !ok {
			encoded, err := json.Marshal(value)
			if err != nil {
				continue
			}
			written = string(encoded)
		}
		if out == nil {
			out = make(map[string]string, len(meta))
		}
		out[key] = written
	}
	return out
}

// sameJSON reports whether a and b are JSON of the same value.
func sameJSON(a, b string) bool {
	var left, right any
	if json.Unmarshal([]byte(a), &left) != nil || json.Unmarshal([]byte(b), &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

// firstText is the first text in parts, as shortText cuts it, or empty.
func firstText(parts []models.ContentPart) string {
	for _, part := range parts {
		if part.Kind == models.ContentKindText && part.Text != "" {
			return shortText(part.Text)
		}
	}
	return ""
}
