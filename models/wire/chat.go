package wire

import (
	"reflect"
	"slices"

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
	// SendEffort sends Sampling.ReasoningEffort as the body field
	// reasoning_effort, which many of the servers that speak this API take.
	// Unset, a request with an effort is refused, since a server that does not
	// know the field ignores it or refuses the call.
	SendEffort bool
}

var _ API = ChatCompletions{}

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
// It sends Sampling.Temperature and MaxTokens, and the ReasoningEffort with
// SendEffort. It refuses a ReasoningSummary, which it cannot carry, and an
// effort it was not told to send.
func (w ChatCompletions) Encode(call Call) (*Request, error) {
	body, names, err := w.encodeRequest(call.Model, call.Request)
	if err != nil {
		return nil, err
	}
	return bearerRequest(call, body, w.CacheKeyField, func() Decoder { return newChatDecoder(names) })
}

// checkReasoning refuses the reasoning settings this wire does not send: they
// would otherwise be accepted and do nothing.
func (w ChatCompletions) checkReasoning(sampling models.Sampling) error {
	if w.SendEffort {
		return refuseReasoningSummary("Chat Completions", sampling)
	}
	if sampling.ReasoningEffort == "" && sampling.ReasoningSummary == "" {
		return nil
	}
	return models.ErrorOf(models.CodeNotSupported, "model: Sampling.ReasoningEffort and ReasoningSummary are not sent by Chat Completions; "+
		"set ChatCompletions.SendEffort for the effort, use the Responses wire, or leave them empty")
}

// encodeRequest is the JSON body of a call, with the names its functions are
// sent by.
func (w ChatCompletions) encodeRequest(model models.ModelConfig, request models.ModelRequest) ([]byte, wireNames, error) {
	if err := w.checkReasoning(request.Sampling); err != nil {
		return nil, wireNames{}, err
	}
	request, names, err := prepared(request, model.Facts, ownForms{reasoning: isReasoningText, lastReasoning: true, callID: anyCallID})
	if err != nil {
		return nil, wireNames{}, err
	}
	tools, err := chatTools(request.Tools, names)
	if err != nil {
		return nil, wireNames{}, err
	}
	body, err := writeBody(chatRequest{
		Model:           model.Name,
		Messages:        chatMessages(request, names),
		Tools:           tools,
		Stream:          true,
		StreamOptions:   &chatStreamOptions{IncludeUsage: true},
		Temperature:     request.Sampling.Temperature,
		MaxTokens:       request.Sampling.MaxTokens,
		ReasoningEffort: request.Sampling.ReasoningEffort,
	}, request)
	return body, names, err
}

// chatMessages converts the system instructions and the history into the
// request's messages. A tool message carries text only, and the tool messages
// of a reply must directly follow it, so the images of a run of Tool Results go
// in one user message after the whole run.
func chatMessages(request models.ModelRequest, names wireNames) []chatMessage {
	messages := make([]chatMessage, 0, len(request.Messages)+1)
	if request.SystemInstructions != "" {
		messages = append(messages, chatMessage{Role: chatRoleSystem, Content: request.SystemInstructions})
	}
	var images []models.ContentPart
	for _, message := range request.Messages {
		if message.Role == models.RoleToolResult {
			messages = append(messages, chatToolResult(message))
			images = append(images, imagesOf(message)...)
			continue
		}
		messages = appendChatImages(messages, images)
		images = nil
		if message.Role == models.RoleAssistant {
			messages = append(messages, chatReply(message, names))
		} else {
			messages = append(messages, chatUserMessage(message.Parts))
		}
	}
	return appendChatImages(messages, images)
}

// chatAttachedImages opens the user message that carries the images of a run
// of Tool Results.
const chatAttachedImages = "Attached image(s) from tool results:"

// chatImageNote ends the text of a tool message whose images follow.
const chatImageNote = "\n[The image(s) of this result follow in the next user message.]"

// appendChatImages adds the user message that carries images, if there are any.
func appendChatImages(messages []chatMessage, images []models.ContentPart) []chatMessage {
	if len(images) == 0 {
		return messages
	}
	caption := models.ContentPart{Kind: models.ContentKindText, Text: chatAttachedImages}
	return append(messages, chatUserMessage(slices.Insert(images, 0, caption)))
}

// chatTools encodes the tools as functions.
func chatTools(specs []models.ToolSpec, names wireNames) ([]chatTool, error) {
	tools := make([]chatTool, 0, len(specs))
	for _, spec := range specs {
		parameters, err := toolSchema(spec, `{}`)
		if err != nil {
			return nil, err
		}
		tools = append(tools, chatTool{Type: "function", Function: chatFunction{Name: names.of(spec.ID), Description: spec.Description, Parameters: parameters}})
	}
	return tools, nil
}

// chatUserMessage is what a person, a notice or the images of Tool Results say:
// their text alone as a string, or text and images as a list. The API has no
// system message in the middle of a conversation, so a notice goes as a user
// message, whose tag tells it apart.
func chatUserMessage(parts []models.ContentPart) chatMessage {
	message := models.Message{Parts: parts}
	if len(imagesOf(message)) == 0 {
		return chatMessage{Role: chatRoleUser, Content: contentOf(models.TextOf(message))}
	}
	content := make([]chatContentPart, 0, len(parts))
	for _, part := range parts {
		if part.Kind == models.ContentKindImage {
			content = append(content, chatContentPart{Type: "image_url", ImageURL: &chatImageURL{URL: imageDataURL(part)}})
		} else {
			content = append(content, chatContentPart{Type: "text", Text: part.Text})
		}
	}
	return chatMessage{Role: chatRoleUser, Content: content}
}

// contentOf is text as the content of a message, which has none when it is empty.
func contentOf(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// chatReply is a reply with its reasoning and its Tool Calls.
func chatReply(message models.Message, names wireNames) chatMessage {
	out := chatMessage{Role: chatRoleAssistant, Content: contentOf(models.TextOf(message)), ReasoningContent: models.ReasoningOf(message)}
	for _, call := range message.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, chatToolCall{
			ID: string(call.ID), Type: "function",
			Function:     chatFunctionCall{Name: names.of(call.ToolID), Arguments: string(call.Arguments)},
			ExtraContent: call.Signature,
		})
	}
	return out
}

// chatToolResult is a Tool Result as a tool message.
func chatToolResult(message models.Message) chatMessage {
	content := resultText(message)
	if len(imagesOf(message)) > 0 {
		content += chatImageNote
	}
	return chatMessage{Role: chatRoleTool, Content: contentOf(content), ToolCallID: string(message.ToolResult.CallID)}
}
