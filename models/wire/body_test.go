package wire

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A body with pictures is written in one place: one that was moved as it grew
// has a place twice as large, and was copied on the way.
func TestABodyWithPicturesIsWrittenInOnePlace(t *testing.T) {
	t.Parallel()
	request := models.ModelRequest{SystemInstructions: "Look at the pictures.", CacheKey: "a-session"}
	for range 8 {
		asked := models.UserMessage(strings.Repeat("if a < b && b > c {\n\treturn \"d\"\n}\n", 100))
		asked.Parts = append(asked.Parts, models.ContentPart{Kind: models.ContentKindImage, MIMEType: "image/png", Data: make([]byte, 1<<18)})
		request.Messages = append(request.Messages, asked, models.AssistantMessage("I see it."))
	}
	request.Messages = append(request.Messages, models.UserMessage("And now?"))
	for name, api := range map[string]API{
		"Anthropic Messages": AnthropicMessages{}, "Responses": Responses{CacheKeyField: "prompt_cache_key"},
		"Chat Completions": ChatCompletions{CacheKeyField: "prompt_cache_key"}, "Gemini": Gemini{},
	} {
		encoded, err := api.Encode(Call{Model: models.ModelConfig{Name: "a-model"}, Request: request, CacheKey: request.CacheKey, Header: http.Header{}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !json.Valid(encoded.Body) {
			t.Errorf("%s: the body is not JSON", name)
		}
		if length, place := len(encoded.Body), cap(encoded.Body); place > length*3/2 {
			t.Errorf("%s: a body of %d bytes stands in a place of %d", name, length, place)
		}
	}
}

// A data URL is the string that its image type and its base64 make, whatever is
// in the type.
func TestAnImageIsWrittenAsItsDataURL(t *testing.T) {
	t.Parallel()
	for _, image := range []models.ContentPart{
		{MIMEType: "image/png", Data: []byte{0xfb, 0xff, 0xfe}},
		{MIMEType: `image/svg+xml; note="<a & b>"`, Data: []byte("x")},
		{MIMEType: "image/png"},
	} {
		got, err := json.Marshal(imageDataURL(image))
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal("data:" + image.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(image.Data))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("the image is written as %s, want %s", got, want)
		}
	}
}
