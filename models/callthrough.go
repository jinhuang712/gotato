package models

// The names of the two Tools through which a Model reaches the Tools a request
// does not declare. A request that declares them holds the same Tool list
// whatever Tools come and go behind them, so its prompt cache stays warm.
const (
	// PickToolName is the local name of the Tool that finds Tools and returns
	// their definitions.
	PickToolName = "pick"
	// CallToolName is the local name of the Tool that runs a Tool by its name.
	CallToolName = "call"
)

// CallEnvelope is what a Model wrote around the arguments of a call it made
// through CallToolName. A ToolCall names the Tool that runs, with the arguments
// that Tool gets, and its envelope lets the call go back to the Model as it was
// written, byte for byte.
type CallEnvelope struct {
	// Before and After are the text before and after the arguments.
	Before string `json:"before"`
	After  string `json:"after,omitempty"`
	// Whole is true when Before is all the Model wrote, because the arguments
	// are not in it as they are: it left them out, or wrote them as a string.
	Whole bool `json:"whole,omitempty"`
}

// Written returns the Tool and the arguments of c as the Model wrote them: those
// of CallToolName for a call made through it, and the call's own otherwise. An
// adapter sends these back in the history.
func (c ToolCall) Written() (toolID string, arguments []byte) {
	if c.Envelope == (CallEnvelope{}) {
		return c.ToolID, c.Arguments
	}
	if c.Envelope.Whole {
		return CallToolName, []byte(c.Envelope.Before)
	}
	return CallToolName, []byte(c.Envelope.Before + string(c.Arguments) + c.Envelope.After)
}
