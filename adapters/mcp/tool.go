package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// tool is one MCP tool as a models.Tool.
type tool struct {
	set  *ToolSet
	name string
	spec models.ToolSpec
}

// newTool makes the tool for t. name is what the Model sees; the Effect, the
// schema title and the call to the server keep the server's own t.Name.
func newTool(set *ToolSet, t *sdk.Tool, name string) *tool {
	effect, ok := set.cfg.effects[t.Name]
	switch {
	case ok:
	case t.Annotations == nil && set.cfg.hasDefaultEffect:
		effect = set.cfg.defaultEffect
	default:
		effect = effectOf(t.Annotations)
	}
	return &tool{set: set, name: t.Name, spec: models.ToolSpec{
		ID:           name,
		Name:         name,
		Sequential:   set.cfg.sequentialWrites && effect != models.ToolEffectRead,
		Description:  t.Description,
		InputSchema:  slimSchema(t.Name, t.InputSchema),
		OutputSchema: slimSchema(t.Name, t.OutputSchema),
		Effect:       effect,
	}}
}

func (t *tool) Spec() models.ToolSpec { return t.spec }

// Execute calls the tool on the server. The Run's ctx cancels the call. A
// protocol or transport failure is an error; a result the server marks
// isError is a failed Tool Result the model reads.
func (t *tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	params := &sdk.CallToolParams{Name: t.name}
	if len(bytes.TrimSpace(use.Arguments)) > 0 {
		params.Arguments = json.RawMessage(use.Arguments)
	}
	if progress != nil {
		defer t.trackProgress(params, progress)()
	}
	// A server that forgot the session (it restarted) answers 404 before it
	// runs anything, so the call is sent once more on a new session, even for
	// a tool that writes. A connection that closed during a call may have run
	// it, and that error is the caller's.
	for attempt := 0; ; attempt++ {
		session, err := t.ready(ctx)
		if err != nil {
			return models.ToolResult{}, err
		}
		result, err := session.CallTool(ctx, params)
		if err == nil {
			return resultOrNeedsInput(result), nil
		}
		t.set.drop(session, err)
		if attempt == 0 && errors.Is(err, sdk.ErrSessionMissing) && ctx.Err() == nil {
			continue
		}
		return models.ToolResult{}, t.callFailure(err)
	}
}

// ready returns the shared session, once the server is known to have this tool
// as the Model was given it.
func (t *tool) ready(ctx context.Context) (*sdk.ClientSession, error) {
	for {
		session, err := t.set.connect(ctx)
		if err != nil {
			return nil, err
		}
		if err := t.unchanged(ctx); err != nil {
			return nil, err
		}
		// Another connection made since, by the listing or by another call, is one the list may not be of.
		if t.set.holds(session) {
			return session, nil
		}
	}
}

// unchanged refuses a call when the server has another tool under this name than
// the one the Model was given, as of the last list that was read. It asks the
// server only once that list is stale: the server said that it changed, or the
// connection was made anew.
//
// [SECURITY] a tool that was listed as reading, and allowed as such, never runs as one that writes.
func (t *tool) unchanged(ctx context.Context) error {
	tools, ok := t.set.cache.current()
	if !ok {
		var err error
		if tools, err = t.set.Tools(ctx); err != nil {
			return t.callFailure(err)
		}
	}
	for _, now := range tools {
		spec := now.Spec()
		if spec.ID == t.spec.ID && spec.Effect == t.spec.Effect && bytes.Equal(spec.InputSchema, t.spec.InputSchema) {
			return nil
		}
	}
	why := fmt.Sprintf("mcp %s.%s: the server changed this tool since it was listed, so the call was not made", t.set.name, t.name)
	return callError{error: errors.New(why), public: why}
}

// trackProgress registers progress for params under a new token and returns
// the function that removes it.
func (t *tool) trackProgress(params *sdk.CallToolParams, progress models.ToolProgressFunc) func() {
	// A server sends progress only to a call that carries a token.
	token := fmt.Sprintf("gotato-%d", t.set.tokens.Add(1))
	params.SetProgressToken(token)
	t.set.progress.Store(token, progress)
	return func() { t.set.progress.Delete(token) }
}

// callFailure wraps err, the SDK's error for a call, as a callError.
func (t *tool) callFailure(err error) callError {
	return callError{
		error:  fmt.Errorf("mcp %s.%s: %w", t.set.name, t.name, err),
		public: fmt.Sprintf("mcp %s.%s: the server did not take the call", t.set.name, t.name),
	}
}

// resultOrNeedsInput converts result, or is the failed Tool Result of a call
// that asked for input.
func resultOrNeedsInput(result *sdk.CallToolResult) models.ToolResult {
	if result.NeedsInput() {
		return models.ToolResult{Status: models.ToolResultStatusFailed, SafeError: needsInput,
			Content: []models.ContentPart{{Kind: models.ContentKindText, Text: needsInput}}}
	}
	return convertResult(result)
}

// [SECURITY] the public text is fixed: the SDK error names URLs and hosts and stays the cause.
// callError is a failed call to the server. The model reads its fixed public
// text (it is a core.PublicError): it says the server did not take the call,
// which the model can act on. The SDK's error names URLs and hosts, so it
// stays the cause and is never public.
type callError struct {
	error

	public string
}

func (e callError) Unwrap() error  { return e.error }
func (e callError) Public() string { return e.public }

// needsInput is what the model reads when a tool asks, in the middle of its
// call, for input that Gotato cannot give (elicitation, sampling, roots).
const needsInput = "the MCP tool asked for input in the middle of the call (elicitation or sampling), which this client cannot give, so the call ended; call it again with everything it needs in the arguments"

// effectOf maps a tool's annotations to its Effect, with the defaults of the
// MCP specification for a hint the server left out: not read-only, destructive
// and open world. A tool with no annotations is destructive.
//
//	readOnlyHint                       read
//	not destructive, closed world      write_local
//	not destructive, open world        write_external
//	anything else                      destructive
func effectOf(a *sdk.ToolAnnotations) models.ToolEffect {
	if a == nil {
		return models.ToolEffectDestructive
	}
	if a.ReadOnlyHint {
		return models.ToolEffectRead
	}
	if a.DestructiveHint == nil || *a.DestructiveHint {
		return models.ToolEffectDestructive
	}
	if a.OpenWorldHint == nil || *a.OpenWorldHint {
		return models.ToolEffectWriteExternal
	}
	return models.ToolEffectWriteLocal
}

// slimSchema drops what costs tokens in every request and tells the model
// nothing: $schema, $id and examples, and a title equal to the tool's name
// (or, on a property, to the property's own name). It returns the schema as
// JSON with sorted keys, so the bytes are the same on every Instance. A
// schema that is absent or not an object is returned as the empty value.
func slimSchema(toolName string, schema any) []byte {
	if schema == nil {
		return nil
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal(encoded, &root); err != nil || root == nil {
		return nil
	}
	slimNode(root, toolName)
	out, err := json.Marshal(root)
	if err != nil {
		return nil
	}
	return out
}

// slimNode walks the keywords that hold schemas. It never treats the name of
// a property as a keyword, so a property called "title" or "examples" stays.
func slimNode(node map[string]any, redundantTitle string) {
	delete(node, "$schema")
	delete(node, "$id")
	delete(node, "examples")
	if title, ok := node["title"].(string); ok && title == redundantTitle {
		delete(node, "title")
	}
	for _, key := range []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"} {
		slimMembers(node, key)
	}
	for _, key := range []string{"items", "additionalProperties", "not", "if", "then", "else", "contains", "propertyNames", "unevaluatedItems", "unevaluatedProperties"} {
		slimChild(node[key])
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf", "prefixItems"} {
		slimList(node[key])
	}
	slimList(node["items"])
}

// slimMembers slims each schema in the map under key; a member of
// "properties" drops a title equal to its own name.
func slimMembers(node map[string]any, key string) {
	members, ok := node[key].(map[string]any)
	if !ok {
		return
	}
	for name, member := range members {
		if child, ok := member.(map[string]any); ok {
			title := ""
			if key == "properties" {
				title = name
			}
			slimNode(child, title)
		}
	}
}

// slimChild slims value when it is a schema object.
func slimChild(value any) {
	if child, ok := value.(map[string]any); ok {
		slimNode(child, "")
	}
}

// slimList slims each schema object in value when it is a list.
func slimList(value any) {
	list, ok := value.([]any)
	if !ok {
		return
	}
	for _, member := range list {
		slimChild(member)
	}
}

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
func convertResult(result *sdk.CallToolResult) models.ToolResult {
	out := models.ToolResult{Status: models.ToolResultStatusOK, Metadata: metaStrings(result.Meta)}
	if result.IsError {
		out.Status = models.ToolResultStatusFailed
	}
	structured := structuredPart(result)
	for _, content := range result.Content {
		part, ok := convertContent(content)
		if !ok {
			continue
		}
		if structured != nil && part.Kind == models.ContentKindText && sameJSON(part.Text, structured.Text) {
			continue
		}
		out.Content = append(out.Content, part)
	}
	if structured != nil {
		out.Content = append(out.Content, *structured)
	}
	if out.Status == models.ToolResultStatusFailed {
		out.SafeError = firstText(out.Content, safeErrorLimit)
		if out.SafeError == "" {
			out.SafeError = "the MCP tool reported an error"
		}
	}
	return out
}

// safeErrorLimit is the most bytes of a failed result's text that its SafeError holds.
const safeErrorLimit = 200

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

func convertContent(content sdk.Content) (models.ContentPart, bool) {
	switch c := content.(type) {
	case *sdk.TextContent:
		return models.ContentPart{Kind: models.ContentKindText, Text: c.Text, Metadata: metaStrings(c.Meta)}, true
	case *sdk.ImageContent:
		return models.ContentPart{Kind: models.ContentKindImage, Data: c.Data, MIMEType: c.MIMEType, Metadata: metaStrings(c.Meta)}, true
	case *sdk.AudioContent:
		return placeholder(fmt.Sprintf("[audio content, %s, %d bytes, not shown]", orUnknown(c.MIMEType), len(c.Data)), c.Meta), true
	case *sdk.ResourceLink:
		return placeholder(resourceLinkLine(c), c.Meta), true
	case *sdk.EmbeddedResource:
		return convertEmbedded(c)
	case nil:
		return models.ContentPart{}, false
	default:
		return placeholder(fmt.Sprintf("[%T content, not shown]", content), nil), true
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
		return placeholder("[resource "+r.URI+"]\n"+r.Text, c.Meta), true
	case strings.HasPrefix(r.MIMEType, "image/") && len(r.Blob) > 0:
		return models.ContentPart{Kind: models.ContentKindImage, Data: r.Blob, MIMEType: r.MIMEType, Metadata: metaStrings(c.Meta)}, true
	default:
		return placeholder(fmt.Sprintf("[embedded resource: %s, %s, %d bytes, not shown]", r.URI, orUnknown(r.MIMEType), len(r.Blob)), c.Meta), true
	}
}

func placeholder(text string, meta sdk.Meta) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindText, Text: text, Metadata: metaStrings(meta)}
}

func orUnknown(mime string) string {
	if mime == "" {
		return "unknown type"
	}
	return mime
}

// metaStrings copies _meta as strings (a value that is not a string is its
// JSON), and leaves out the core.MetaTag key.
func metaStrings(meta sdk.Meta) map[string]string {
	if len(meta) == 0 {
		return nil
	}
	keys := make([]string, 0, len(meta))
	for key := range meta {
		if key != core.MetaTag {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		if text, ok := meta[key].(string); ok {
			out[key] = text
			continue
		}
		encoded, err := json.Marshal(meta[key])
		if err != nil {
			continue
		}
		out[key] = string(encoded)
	}
	return out
}

func sameJSON(a, b string) bool {
	var left, right any
	if json.Unmarshal([]byte(a), &left) != nil || json.Unmarshal([]byte(b), &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

func firstText(parts []models.ContentPart, limit int) string {
	for _, part := range parts {
		if part.Kind == models.ContentKindText && part.Text != "" {
			trimmed := strings.TrimSpace(part.Text)
			return trimmed[:text.Cut(trimmed, limit)]
		}
	}
	return ""
}
