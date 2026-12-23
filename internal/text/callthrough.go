package text

import "encoding/json"

// CallThrough writes the call of a tool that stands behind the tool call, as
// the model makes it: call {"name":"read_segment","parameters":{"segment":1}}.
// input is the tool's own input, so what a model copies always fits the tool's
// schema. Marshal writes the < of a tag as \u003c, which leaves nothing to
// escape when the text goes into a Segment or a request.
// [CONTRACT] a model runs an undeclared tool only through call, whose arguments are JSON; words like read_result(ref) name a tool its list does not have, and %q escapes as Go does and not as JSON.
func CallThrough(call, tool string, input any) string {
	arguments, _ := json.Marshal(struct {
		Name       string `json:"name"`
		Parameters any    `json:"parameters"`
	}{tool, input})
	return call + " " + string(arguments)
}
