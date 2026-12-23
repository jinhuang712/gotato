package wire

import (
	"encoding/json"
	"fmt"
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

// at is the value in a JSON body at a path of field names and indexes.
func at(t *testing.T, body any, path ...any) any {
	t.Helper()
	for i, step := range path {
		var found bool
		switch value := body.(type) {
		case map[string]any:
			name, _ := step.(string)
			body, found = value[name]
		case []any:
			if n, ok := step.(int); ok && n < len(value) {
				body, found = value[n], true
			}
		}
		if !found {
			t.Fatalf("the body has nothing at %v", path[:i+1])
		}
	}
	return body
}

// eachAt is the field of every element of a list, joined by commas.
func eachAt(t *testing.T, list any, field string) string {
	t.Helper()
	elements, ok := list.([]any)
	if !ok {
		t.Fatalf("%v is no list", list)
	}
	values := make([]string, len(elements))
	for i, element := range elements {
		values[i] = fmt.Sprint(at(t, element, field))
	}
	return strings.Join(values, ",")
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
	want := `{"content":[{"text":"a.png: image, 2×2","type":"text"},{"source":{"data":"iVBORw==","media_type":"image/png","type":"base64"},"type":"image"}],"tool_use_id":"c1","type":"tool_result"}`
	if got := jsonOf(t, at(t, encodeBody(t, AnthropicMessages{}, toolImageRequest(testImage)), "messages", 2, "content", 0)); got != want {
		t.Fatalf("tool_result = %s\nwant %s", got, want)
	}
	if content := at(t, encodeBody(t, AnthropicMessages{}, toolImageRequest()), "messages", 2, "content", 0, "content"); content != "a.png: image, 2×2" {
		t.Fatalf("text-only content = %#v", content)
	}
}

// functionOutput is the output of the function_call_output that ends the
// input of a Responses request.
func functionOutput(t *testing.T, body map[string]any) any {
	t.Helper()
	items, _ := body["input"].([]any)
	last := at(t, items, len(items)-1)
	if kind := at(t, last, "type"); kind != "function_call_output" {
		t.Fatalf("the last item is a %v, want the function_call_output", kind)
	}
	return at(t, last, "output")
}

// On Responses, and in its ChatGPT plan mode, a function_call_output with an
// image holds input_text and input_image items; text alone stays a string.
func TestResponsesToolResultCarriesItsImage(t *testing.T) {
	want := `[{"text":"a.png: image, 2×2","type":"input_text"},{"detail":"auto","image_url":"` + imageDataURLWant + `","type":"input_image"}]`
	for _, api := range []Responses{{}, {ChatGPTPlan: true}} {
		if got := jsonOf(t, functionOutput(t, encodeBody(t, api, toolImageRequest(testImage)))); got != want {
			t.Fatalf("plan %v: output = %s\nwant %s", api.ChatGPTPlan, got, want)
		}
		if output := functionOutput(t, encodeBody(t, api, toolImageRequest())); output != "a.png: image, 2×2" {
			t.Fatalf("plan %v: text-only output = %#v", api.ChatGPTPlan, output)
		}
	}
}

// On Gemini a functionResponse carries its images in parts[].inlineData.
func TestGeminiToolResultCarriesItsImage(t *testing.T) {
	want := `[{"inlineData":{"data":"iVBORw==","mimeType":"image/png"}}]`
	if got := jsonOf(t, at(t, encodeBody(t, Gemini{}, toolImageRequest(testImage)), "contents", 2, "parts", 0, "functionResponse", "parts")); got != want {
		t.Fatalf("functionResponse.parts = %s\nwant %s", got, want)
	}
}

// On chat completions a tool message is text that says the image follows,
// and one user message after the run of tool messages carries the images.
func TestChatToolResultImagesFollowTheRunOfToolMessages(t *testing.T) {
	request := toolImageRequest(testImage)
	request.Messages[1].ToolCalls = append(request.Messages[1].ToolCalls, models.ToolCall{ID: "c2", ToolID: "read", Arguments: []byte(`{"path":"b.txt"}`)})
	request.Messages = append(request.Messages, echoResult("c2"), models.UserMessage("next"))
	messages := at(t, encodeBody(t, ChatCompletions{}, request), "messages")
	if got := eachAt(t, messages, "role"); got != "user,assistant,tool,tool,user,user" {
		t.Fatalf("roles = %s", got)
	}
	if content := fmt.Sprint(at(t, messages, 2, "content")); !strings.HasPrefix(content, "a.png: image, 2×2\n") || !strings.Contains(content, "follow") {
		t.Fatalf("tool content = %q", content)
	}
	if content := at(t, messages, 3, "content"); content != "echoed" {
		t.Fatalf("second tool content = %#v", content)
	}
	want := `[{"text":"` + chatAttachedImages + `","type":"text"},{"image_url":{"url":"` + imageDataURLWant + `"},"type":"image_url"}]`
	if got := jsonOf(t, at(t, messages, 4, "content")); got != want {
		t.Fatalf("attached = %s\nwant %s", got, want)
	}
}

// A chat request whose tool results hold no image adds no user message.
func TestChatTextToolResultAddsNoMessage(t *testing.T) {
	messages := at(t, encodeBody(t, ChatCompletions{}, toolImageRequest()), "messages")
	if roles := eachAt(t, messages, "role"); roles != "user,assistant,tool" || at(t, messages, 2, "content") != "a.png: image, 2×2" {
		t.Fatalf("messages = %s", jsonOf(t, messages))
	}
}

// A Tool Result whose text and images alternate is sent in that order, each
// text before the image it speaks of, on Anthropic and on Responses.
func TestToolResultKeepsTheOrderOfItsParts(t *testing.T) {
	second := models.ContentPart{Kind: models.ContentKindText, Text: "Image 2, part 2."}
	request := toolImageRequest(testImage, second, testImage)
	blocks := at(t, encodeBody(t, AnthropicMessages{}, request), "messages", 2, "content", 0, "content")
	if kinds := eachAt(t, blocks, "type"); kinds != "text,image,text,image" || at(t, blocks, 2, "text") != second.Text {
		t.Fatalf("anthropic blocks = %s", jsonOf(t, blocks))
	}
	items := functionOutput(t, encodeBody(t, Responses{}, request))
	if kinds := eachAt(t, items, "type"); kinds != "input_text,input_image,input_text,input_image" || at(t, items, 2, "text") != second.Text {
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
