package wire

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/jinhuang712/gotato/models"
)

// ChatCompletions is the OpenAI-compatible Chat Completions wire API, spoken by
// OpenAI and by most compatible servers. The zero value is the default.
type ChatCompletions struct {
	// CacheKeyField names the top-level body field that carries the request's
	// cache key, for a server that routes its prompt cache by one. Empty sends
	// no field: the Chat Completions API names none of its own. "none" is the
	// same. It must not name a field the request already sends.
	CacheKeyField string
}

// Validate refuses a CacheKeyField that names a field the request already
// sends, which the cache key would silently replace. New calls it.
func (w ChatCompletions) Validate() error {
	return checkCacheKeyField(w.CacheKeyField, reflect.TypeFor[chatRequest](), chatReservedFields)
}

// chatReservedFields are the top-level fields the request carries besides the
// ones its encoder struct declares: fields the API takes that a cache key must
// not replace either.
var chatReservedFields = []string{"tool_choice", "parallel_tool_calls", "max_completion_tokens", "response_format", "stop", "n", "user", "metadata", "store"}

// Encode implements API. The model's facts steer one thing: with
// RoundReasoning the reasoning of an earlier Round is left out of the history.
// The Chat Completions API has no native form of deferred tools, so a Session
// with a catalog gets the tools loaded so far, and the list grows when one
// loads. It sends Sampling.Temperature and MaxTokens, and refuses a request
// that sets a reasoning effort or summary, which it cannot carry.
func (w ChatCompletions) Encode(call Call) (*Request, error) {
	body, names, err := encodeChatRequest(call.Model, call.Request)
	if err != nil {
		return nil, err
	}
	return bearerRequest(call, body, w.cacheKeyField(), func() Decoder { return newChatDecoder(names) })
}

func (w ChatCompletions) cacheKeyField() string {
	if w.CacheKeyField == cacheKeyFieldNone {
		return ""
	}
	return w.CacheKeyField
}

func encodeChatRequest(model models.ModelConfig, request models.ModelRequest) ([]byte, map[string]string, error) {
	if err := refuseReasoningConfig("Chat Completions", request.Sampling); err != nil {
		return nil, nil, err
	}
	names, err := functionNames(request)
	if err != nil {
		return nil, nil, err
	}
	messages, err := chatMessages(model, request, names)
	if err != nil {
		return nil, nil, err
	}
	tools, err := chatTools(request.Tools, names)
	if err != nil {
		return nil, nil, err
	}
	payload := chatRequest{Model: model.Name, Messages: messages, Tools: tools, Stream: true, StreamOptions: &chatStreamOptions{IncludeUsage: true}}
	payload.Temperature = request.Sampling.Temperature
	payload.MaxTokens = request.Sampling.MaxTokens
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("model: encode request: %w", err)
	}
	return body, names, nil
}

// chatMessages converts the system instructions and the history into the
// request's messages.
func chatMessages(model models.ModelConfig, request models.ModelRequest, names map[string]string) ([]chatMessage, error) {
	messages := make([]chatMessage, 0, len(request.Messages)+1)
	if request.SystemInstructions != "" {
		messages = append(messages, chatMessage{Role: "system", Content: request.SystemInstructions})
	}
	start := roundStart(request.Messages)
	var images []models.ContentPart
	for i, message := range request.Messages {
		if message.Role != models.RoleToolResult {
			messages, images = flushChatImages(messages, images)
		}
		replay := keepsReasoning(model.Facts.RoundReasoning, i, start)
		converted, err := convertChatMessage(message, names, replay)
		if err != nil {
			return nil, err
		}
		// A reply that was only reasoning has nothing left to send.
		if replay == reasoningDropped && converted.Role == "assistant" && converted.Content == "" && len(converted.ToolCalls) == 0 && models.ReasoningOf(message) != "" {
			continue
		}
		messages = append(messages, converted)
		images = append(images, chatToolResultImages(message)...)
	}
	messages, _ = flushChatImages(messages, images)
	return messages, nil
}

// chatAttachedImages opens the user message that carries the images of a run
// of Tool Results.
const chatAttachedImages = "Attached image(s) from tool results:"

// chatImageNote ends the text of a tool message whose images follow.
const chatImageNote = "\n[The image(s) of this result follow in the next user message.]"

// chatToolResultImages is the images of a Tool Result Message, and none for
// any other Message.
func chatToolResultImages(message models.Message) []models.ContentPart {
	if message.Role != models.RoleToolResult {
		return nil
	}
	return toolResultImages(message)
}

// flushChatImages adds one user message that carries images, if there are
// any, and returns the messages with no images left pending. A tool message
// carries text only, and the tool messages of a reply must directly follow
// it, so the images of a run of Tool Results go after the whole run.
func flushChatImages(messages []chatMessage, images []models.ContentPart) ([]chatMessage, []models.ContentPart) {
	if len(images) == 0 {
		return messages, nil
	}
	parts := make([]chatContentPart, 0, len(images)+1)
	parts = append(parts, chatContentPart{Type: "text", Text: chatAttachedImages})
	for _, image := range images {
		parts = append(parts, chatContentPart{Type: "image_url", ImageURL: &chatImageURL{URL: imageDataURL(image)}})
	}
	return append(messages, chatMessage{Role: "user", Parts: parts}), nil
}

// chatTools encodes the tools as functions.
func chatTools(specs []models.ToolSpec, names map[string]string) ([]chatTool, error) {
	tools := make([]chatTool, 0, len(specs))
	for _, spec := range specs {
		name, err := assignFunctionName(names, spec.ID)
		if err != nil {
			return nil, err
		}
		parameters, err := toolSchema(spec, `{}`)
		if err != nil {
			return nil, err
		}
		tools = append(tools, chatTool{Type: "function", Function: chatFunction{Name: name, Description: spec.Description, Parameters: parameters}})
	}
	return tools, nil
}

func convertChatMessage(message models.Message, names map[string]string, replay reasoningReplay) (chatMessage, error) {
	if message.Role == models.RoleToolResult {
		return chatToolResultMessage(message), nil
	}
	role, err := chatRole(message.Role)
	if err != nil {
		return chatMessage{}, err
	}
	if err := checkChatParts(message.Parts); err != nil {
		return chatMessage{}, err
	}
	out := chatMessage{Role: role, Content: models.TextOf(message)}
	if role == string(models.RoleAssistant) && replay == reasoningKept {
		out.ReasoningContent = models.ReasoningOf(message)
	}
	if out.ToolCalls, err = chatToolCalls(message.ToolCalls, names); err != nil {
		return chatMessage{}, err
	}
	return out, nil
}

// chatToolResultMessage is a Tool Result as a tool message.
func chatToolResultMessage(message models.Message) chatMessage {
	content := toolResultOutput(message)
	if len(toolResultImages(message)) > 0 {
		content += chatImageNote
	}
	callID := ""
	if message.ToolResult != nil {
		callID = string(message.ToolResult.CallID)
	}
	return chatMessage{Role: "tool", Content: content, ToolCallID: callID}
}

// chatRole is the wire role of a user, notice or assistant Message; it refuses
// any other role.
func chatRole(messageRole models.Role) (string, error) {
	role := string(messageRole)
	if messageRole == models.RoleNotice {
		// Chat Completions has no system message mid-conversation: a notice
		// (F4.4) goes as a user message on the wire, and the Record keeps
		// it a notice. Its tag comes from where the notice is built.
		role = string(models.RoleUser)
	}
	if role != string(models.RoleUser) && role != string(models.RoleAssistant) {
		return "", fmt.Errorf("model: unsupported Message role %q", role)
	}
	return role, nil
}

// checkChatParts refuses a Part with content that is neither text nor
// reasoning.
func checkChatParts(parts []models.ContentPart) error {
	for _, part := range parts {
		if part.Kind != models.ContentKindText && part.Kind != models.ContentKindReasoning && (part.Text != "" || len(part.Data) > 0) {
			return fmt.Errorf("model: unsupported content kind %q", part.Kind)
		}
	}
	return nil
}

// chatToolCalls replays the Tool Calls of an assistant Message.
func chatToolCalls(calls []models.ToolCall, names map[string]string) ([]chatToolCall, error) {
	var out []chatToolCall
	for _, call := range calls {
		name, err := assignFunctionName(names, call.ToolID)
		if err != nil {
			return nil, err
		}
		wire := chatToolCall{ID: string(call.ID), Type: "function", Function: chatFunctionCall{Name: name, Arguments: string(replayArguments(call.Arguments))}}
		// The call's extra_content goes back as it came. Another wire API's
		// artifact, such as a Responses item ID, is not an object.
		if isJSONObject(call.Signature) {
			wire.ExtraContent = json.RawMessage(call.Signature)
		}
		out = append(out, wire)
	}
	return out, nil
}

type chatRequest struct {
	Model         string             `json:"model"`
	Messages      []chatMessage      `json:"messages"`
	Tools         []chatTool         `json:"tools,omitempty"`
	Stream        bool               `json:"stream"`
	StreamOptions *chatStreamOptions `json:"stream_options,omitempty"`
	Temperature   *float64           `json:"temperature,omitempty"`
	MaxTokens     uint32             `json:"max_tokens,omitempty"`
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}
type chatTool struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}
type chatFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content,omitempty"`
	// ReasoningContent is the model's thinking (DeepSeek), streamed as
	// delta.reasoning_content; a thinking model requires it back.
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitempty"`
	// Parts, when set, is sent as the content in place of Content: text and
	// images, which only a user message carries.
	Parts []chatContentPart `json:"-"`
}

// MarshalJSON sends Parts as the content when the message has them.
func (m chatMessage) MarshalJSON() ([]byte, error) {
	type plain chatMessage
	if len(m.Parts) == 0 {
		return json.Marshal(plain(m))
	}
	return json.Marshal(struct {
		plain
		Content []chatContentPart `json:"content"`
	}{plain(m), m.Parts})
}

// chatContentPart is one piece of a message's content: text or an image.
type chatContentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *chatImageURL `json:"image_url,omitempty"`
}

type chatImageURL struct {
	URL string `json:"url"`
}
type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
	// ExtraContent is provider data on a call, kept as it came: Gemini puts
	// the thought signature it requires back here (google.thought_signature).
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
}
type chatFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ChatCompletions implements this Extension, which the compiler checks here.
var _ API = ChatCompletions{}
