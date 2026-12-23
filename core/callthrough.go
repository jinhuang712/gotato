package core

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// throughTool declares call, the Tool the Model runs an undeclared Tool with. Its
// two members have the words of a definition, and the name comes first by the
// alphabet too, since some providers sort a schema and a Model writes the members
// in the order it is shown: with the Tool named last, it fills arguments blindly. It
// runs nothing itself: a call made through it is opened when the reply ends
// (openCall), and from then on it is a call of the Tool it names, with that
// Tool's schema, Effect, order and Result.
type throughTool struct{}

func (throughTool) Spec() models.ToolSpec {
	return models.ToolSpec{
		ID: models.CallToolName, Name: models.CallToolName,
		Description: "Run a tool that is not in your list, by its name and with the arguments its definition asks for. " +
			"Definitions come from notices in the conversation and from pick.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{` +
			`"name":{"type":"string","description":"Name of the tool"},"parameters":{"type":"object","description":"Arguments for the tool, as its definition asks"}},"required":["name"]}`),
		Effect: models.ToolEffectRead,
	}
}

// Execute runs for a call that could not be opened and still fits the schema,
// such as one that names call itself.
func (throughTool) Execute(context.Context, models.ToolUse, models.ToolProgressFunc) (models.ToolResult, error) {
	const shape = `call takes {"name": name, "parameters": {...}}, where name is a tool found with pick or defined in a notice`
	return models.ToolResult{}, runtimeError(models.CodeToolArgumentFailure, models.CallToolName, shape, nil)
}

// openCalls opens every call of a reply that was made through call.
func openCalls(reply models.Message) models.Message {
	for i, call := range reply.ToolCalls {
		reply.ToolCalls[i] = openCall(call)
	}
	return reply
}

// openCall turns a call made through call into the call of the Tool it names,
// and keeps what the Model wrote in its Envelope. A call whose arguments cannot
// be read, or hold a member that call does not take, stays as it is and fails
// like any call with bad arguments, so the Model reads what to write instead.
func openCall(call models.ToolCall) models.ToolCall {
	if call.ToolID != models.CallToolName || !json.Valid(call.Arguments) {
		return call
	}
	inside, ok := readCall(call.Arguments)
	if !ok || inside.tool == models.CallToolName {
		return call
	}
	call.Envelope = models.CallEnvelope{Before: string(call.Arguments), Whole: true}
	call.ToolID, call.Arguments = inside.tool, inside.arguments
	if inside.end > 0 {
		written := call.Envelope.Before
		call.Envelope = models.CallEnvelope{Before: written[:inside.start], After: written[inside.end:]}
	}
	return call
}

// calledTool is what the arguments of call name: a Tool and its arguments, and
// where in the text the arguments are. end is 0 when they are not there as they
// are.
type calledTool struct {
	tool       string
	arguments  []byte
	start, end int
}

// readCall reads the arguments of call; ok is false when they name no Tool or
// hold arguments that are no JSON object.
func readCall(written []byte) (called calledTool, ok bool) {
	decoder := json.NewDecoder(bytes.NewReader(written))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return calledTool{}, false
	}
	called.arguments = []byte(`{}`)
	for decoder.More() {
		if !called.readMember(decoder, written) {
			return calledTool{}, false
		}
	}
	called.tool = strings.TrimSpace(called.tool)
	return called, called.tool != ""
}

// readMember reads the next member of the object in written, and keeps the two
// that call has. ok is false when it cannot be read, or is none that a call
// takes: a Model may write its arguments as another member, and the Tool would
// run without them.
func (c *calledTool) readMember(decoder *json.Decoder, written []byte) (ok bool) {
	key, err := decoder.Token()
	if err != nil {
		return false
	}
	var value json.RawMessage
	if err := decoder.Decode(&value); err != nil {
		return false
	}
	switch key {
	case "name":
		return json.Unmarshal(value, &c.tool) == nil
	case "parameters":
		return c.take(written, value, int(decoder.InputOffset()))
	}
	return key == ToolCallRecapArgument
}

// take keeps value, which ends at end of written, as the arguments. A model may
// write them as null, or as a string that holds the object.
func (c *calledTool) take(written, value []byte, end int) bool {
	c.start, c.end = 0, 0
	var quoted string
	switch {
	case bytes.Equal(value, []byte("null")):
		c.arguments = []byte(`{}`)
	case value[0] == '"' && json.Unmarshal(value, &quoted) == nil && json.Valid([]byte(quoted)):
		c.arguments = []byte(strings.TrimSpace(quoted))
	default:
		c.arguments = bytes.Clone(value)
		if start := end - len(value); start > 0 && bytes.Equal(written[start:end], value) {
			c.start, c.end = start, end
		}
	}
	return len(c.arguments) > 0 && c.arguments[0] == '{'
}
