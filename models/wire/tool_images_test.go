package wire

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// imageDataURLWant is the data URL of the image toolImageRequest sends.
const imageDataURLWant = "data:image/png;base64,iVBORw=="

// testImage is the image part the tests send.
var testImage = models.ContentPart{Kind: models.ContentKindImage, MIMEType: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}}

// toolImageRequest is a request whose history ends with a call to read and
// its result: a text part followed by extra.
func toolImageRequest(extra ...models.ContentPart) models.ModelRequest {
	parts := append([]models.ContentPart{{Kind: models.ContentKindText, Text: "a.png: image, 2×2"}}, extra...)
	return models.ModelRequest{
		Tools: []models.ToolSpec{{ID: "read"}},
		Messages: []models.Message{
			models.UserMessage("look"),
			{Role: models.RoleAssistant, ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "read", Arguments: []byte(`{"path":"a.png"}`)}}},
			{Role: models.RoleToolResult, Parts: parts, ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}},
		},
	}
}

// encodeBody encodes request on api and decodes the body as JSON.
func encodeBody(t *testing.T, api API, request models.ModelRequest) map[string]any {
	t.Helper()
	encoded, err := api.Encode(Call{Model: modelOf(models.ModelFacts{}), Request: request})
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(encoded.Body, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// jsonOf is v as compact JSON.
func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// On Anthropic a tool_result with an image holds its text and the image as
// blocks; one with text alone keeps its content a string.
func TestAnthropicToolResultCarriesItsImage(t *testing.T) {
	body := encodeBody(t, AnthropicMessages{}, toolImageRequest(testImage))
	messages := body["messages"].([]any)
	result := messages[2].(map[string]any)["content"].([]any)[0]
	want := `{"content":[{"text":"a.png: image, 2×2","type":"text"},{"source":{"data":"iVBORw==","media_type":"image/png","type":"base64"},"type":"image"}],"tool_use_id":"c1","type":"tool_result"}`
	if got := jsonOf(t, result); got != want {
		t.Fatalf("tool_result = %s\nwant %s", got, want)
	}

	body = encodeBody(t, AnthropicMessages{}, toolImageRequest())
	result = body["messages"].([]any)[2].(map[string]any)["content"].([]any)[0]
	if content := result.(map[string]any)["content"]; content != "a.png: image, 2×2" {
		t.Fatalf("text-only content = %#v", content)
	}
}

// On Responses, and in its ChatGPT plan mode, a function_call_output with an
// image holds input_text and input_image items; text alone stays a string.
func TestResponsesToolResultCarriesItsImage(t *testing.T) {
	want := `[{"text":"a.png: image, 2×2","type":"input_text"},{"detail":"auto","image_url":"` + imageDataURLWant + `","type":"input_image"}]`
	for _, api := range []Responses{{}, {ChatGPTPlan: true}} {
		output := responsesFunctionCallOutput(t, encodeBody(t, api, toolImageRequest(testImage)))
		if got := jsonOf(t, output); got != want {
			t.Fatalf("plan %v: output = %s\nwant %s", api.ChatGPTPlan, got, want)
		}
		output = responsesFunctionCallOutput(t, encodeBody(t, api, toolImageRequest()))
		if output != "a.png: image, 2×2" {
			t.Fatalf("plan %v: text-only output = %#v", api.ChatGPTPlan, output)
		}
	}
}

// responsesFunctionCallOutput is the output of the one function_call_output
// item in body.
func responsesFunctionCallOutput(t *testing.T, body map[string]any) any {
	t.Helper()
	for _, item := range body["input"].([]any) {
		if fields := item.(map[string]any); fields["type"] == "function_call_output" {
			return fields["output"]
		}
	}
	t.Fatal("no function_call_output")
	return nil
}

// On Gemini a functionResponse carries its images in parts[].inlineData.
func TestGeminiToolResultCarriesItsImage(t *testing.T) {
	body := encodeBody(t, Gemini{}, toolImageRequest(testImage))
	contents := body["contents"].([]any)
	part := contents[2].(map[string]any)["parts"].([]any)[0].(map[string]any)["functionResponse"].(map[string]any)
	parts := part["parts"].([]any)
	want := `[{"inlineData":{"data":"iVBORw==","mimeType":"image/png"}}]`
	if got := jsonOf(t, parts); got != want {
		t.Fatalf("functionResponse.parts = %s\nwant %s", got, want)
	}
}

// On chat completions a tool message is text that says the image follows,
// and one user message after the run of tool messages carries the images.
func TestChatToolResultImagesFollowTheRunOfToolMessages(t *testing.T) {
	request := toolImageRequest(testImage)
	request.Messages[1].ToolCalls = append(request.Messages[1].ToolCalls, models.ToolCall{ID: "c2", ToolID: "read", Arguments: []byte(`{"path":"b.txt"}`)})
	request.Messages = append(request.Messages, echoResult("c2"), models.UserMessage("next"))
	messages := encodeBody(t, ChatCompletions{}, request)["messages"].([]any)
	roles := make([]string, len(messages))
	for i, message := range messages {
		roles[i] = message.(map[string]any)["role"].(string)
	}
	if got := strings.Join(roles, ","); got != "user,assistant,tool,tool,user,user" {
		t.Fatalf("roles = %s", got)
	}
	if content := messages[2].(map[string]any)["content"].(string); !strings.HasPrefix(content, "a.png: image, 2×2\n") || !strings.Contains(content, "follow") {
		t.Fatalf("tool content = %q", content)
	}
	if content := messages[3].(map[string]any)["content"]; content != "echoed" {
		t.Fatalf("second tool content = %#v", content)
	}
	want := `[{"text":"` + chatAttachedImages + `","type":"text"},{"image_url":{"url":"` + imageDataURLWant + `"},"type":"image_url"}]`
	if got := jsonOf(t, messages[4].(map[string]any)["content"]); got != want {
		t.Fatalf("attached = %s\nwant %s", got, want)
	}
}

// A chat request whose tool results hold no image adds no user message.
func TestChatTextToolResultAddsNoMessage(t *testing.T) {
	messages := encodeBody(t, ChatCompletions{}, toolImageRequest())["messages"].([]any)
	if len(messages) != 3 || messages[2].(map[string]any)["content"] != "a.png: image, 2×2" {
		t.Fatalf("messages = %s", jsonOf(t, messages))
	}
}

// A Tool Result whose text and images alternate is sent in that order, each
// text before the image it speaks of, on Anthropic and on Responses.
func TestToolResultKeepsTheOrderOfItsParts(t *testing.T) {
	second := models.ContentPart{Kind: models.ContentKindText, Text: "Image 2, part 2."}
	request := toolImageRequest(testImage, second, testImage)

	messages := encodeBody(t, AnthropicMessages{}, request)["messages"].([]any)
	blocks := messages[2].(map[string]any)["content"].([]any)[0].(map[string]any)["content"].([]any)
	kinds := make([]string, len(blocks))
	for i, block := range blocks {
		kinds[i] = block.(map[string]any)["type"].(string)
	}
	if got := strings.Join(kinds, ","); got != "text,image,text,image" || blocks[2].(map[string]any)["text"] != second.Text {
		t.Fatalf("anthropic blocks = %s", jsonOf(t, blocks))
	}

	items := responsesFunctionCallOutput(t, encodeBody(t, Responses{}, request)).([]any)
	for i, item := range items {
		kinds[i] = item.(map[string]any)["type"].(string)
	}
	if got := strings.Join(kinds, ","); got != "input_text,input_image,input_text,input_image" || items[2].(map[string]any)["text"] != second.Text {
		t.Fatalf("responses items = %s", jsonOf(t, items))
	}
}

// On Responses a model that reads an image past the edge high detail holds is
// sent each image, of a person and of a tool, at original detail, which the
// API would otherwise shrink; any other model is sent it at auto.
func TestResponsesSendsALargeImageAtOriginalDetail(t *testing.T) {
	request := toolImageRequest(testImage)
	request.Messages[0].Parts = append(request.Messages[0].Parts, testImage)
	for _, c := range []struct {
		edge int
		want string
	}{{0, "auto"}, {responsesHighDetailEdge, "auto"}, {6000, "original"}} {
		encoded, err := Responses{}.Encode(Call{Model: modelOf(models.ModelFacts{ImageEdgePixels: c.edge}), Request: request})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(encoded.Body), `"detail":"`+c.want+`"`); got != 2 {
			t.Errorf("an edge of %d sent %d images at %s, want the 2 of the request:\n%s", c.edge, got, c.want, encoded.Body)
		}
	}
}
