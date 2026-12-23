package wire

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jinhuang712/gotato/models"
)

// imageDataURL is an image Part as a base64 data URL.
func imageDataURL(part models.ContentPart) string {
	return "data:" + part.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(part.Data)
}

// prepared is request as sendable makes it, with the names its Tools are sent
// by.
func prepared(request models.ModelRequest, facts models.ModelFacts, own func(models.ContentPart) bool) (models.ModelRequest, toolNames, error) {
	request, err := sendable(request, facts, own)
	if err != nil {
		return models.ModelRequest{}, toolNames{}, err
	}
	names, err := newToolNames(request)
	return request, names, err
}

// toolSchema returns a Tool's input schema for the wire: the spec's own, or
// fallback when it has none (each wire API names its own empty schema). A
// schema that is not valid JSON is refused.
func toolSchema(spec models.ToolSpec, fallback string) (json.RawMessage, error) {
	schema := spec.InputSchema
	if len(schema) == 0 {
		schema = []byte(fallback)
	}
	if !json.Valid(schema) {
		return nil, fmt.Errorf("model: Tool %q has invalid InputSchema", spec.ID)
	}
	return json.RawMessage(schema), nil
}

// refuseReasoningConfig refuses a request that sets Sampling.ReasoningEffort
// or ReasoningSummary on a wire API that sends neither; the setting would
// otherwise be accepted and do nothing.
func refuseReasoningConfig(wire string, sampling models.Sampling) error {
	if sampling.ReasoningEffort == "" && sampling.ReasoningSummary == "" {
		return nil
	}
	return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("model: Sampling.ReasoningEffort and ReasoningSummary are not sent by %s; use the Responses wire or leave them empty", wire))
}

// refuseReasoningSummary refuses a request that sets Sampling.ReasoningSummary
// on a wire API that sends the effort and not the summary; the setting would
// otherwise be accepted and do nothing.
func refuseReasoningSummary(wire string, sampling models.Sampling) error {
	if sampling.ReasoningSummary == "" {
		return nil
	}
	return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("model: Sampling.ReasoningSummary is not sent by %s; use the Responses wire or leave it empty", wire))
}

// bearerRequest finishes an encoded body as a Request of the OpenAI wire APIs:
// the call's cache key in the body field, and its API key as a bearer token.
func bearerRequest(call Call, body []byte, cacheKeyField string, newDecoder func() Decoder) (*Request, error) {
	body, err := withCacheKeyField(body, cacheKeyField, call.CacheKey)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	if call.APIKey != "" {
		header.Set("Authorization", "Bearer "+call.APIKey)
	}
	return &Request{Body: body, Header: header, NewDecoder: newDecoder}, nil
}
