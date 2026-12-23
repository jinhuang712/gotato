package wire

import (
	"encoding/json"
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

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

// refuseReasoningSummary refuses a request that sets Sampling.ReasoningSummary
// on a wire API that sends the effort and not the summary; the setting would
// otherwise be accepted and do nothing.
func refuseReasoningSummary(wire string, sampling models.Sampling) error {
	if sampling.ReasoningSummary == "" {
		return nil
	}
	return models.ErrorOf(models.CodeNotSupported, fmt.Sprintf("model: Sampling.ReasoningSummary is not sent by %s; use the Responses wire or leave it empty", wire))
}
