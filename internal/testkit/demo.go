package testkit

import (
	"context"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// EchoModel answers "echo: <last user text>" and ends the Turn. It is the
// CLI's default Model.
type EchoModel struct{ noConfig }

// Stream implements models.Model.
func (EchoModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	prompt, _ := lastPrompt(request)
	return &stream{events: Text("echo: " + prompt)}, nil
}

// DemoModel exercises the Tool loop deterministically: when the last user
// text is "use-tool" and no tool result follows it, it calls demo.echo with
// {"value":"from-tool"}; when it is "use-big-tool" it calls demo.echo with a
// value of more than demoBigBytes bytes, which the Session spills; otherwise
// it answers "demo response: <text>".
type DemoModel struct{ noConfig }

const (
	// demoRecap is what DemoModel answers when it is asked for a Recap (a last
	// user message that text.IsRecapAsk accepts: the ask of a compaction or of
	// a merge), so a compaction with the model's Recap can run in the CLI
	// without a provider.
	demoRecap = "## What happened\n- the user talked with the demo model\n## Key facts\n- the demo tool returned from-tool"
	// demoLine is the line that DemoModel repeats in a large value.
	demoLine = "demo line of a large tool result\n"
	// demoBigBytes is the size that the value DemoModel passes to demo.echo for
	// the prompt "use-big-tool" exceeds: past one page, so the result is
	// spilled.
	demoBigBytes = 48 << 10
)

// DemoToolID is the Tool DemoModel calls.
const DemoToolID = "demo.echo"

// Stream implements models.Model.
func (DemoModel) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	return &stream{events: playDemo(request)}, nil
}

func playDemo(request models.ModelRequest) Script {
	prompt, answered := lastPrompt(request)
	switch command := strings.TrimSpace(prompt); {
	case text.IsRecapAsk(prompt):
		return Text(demoRecap)
	case command == "use-tool" && !answered:
		return ToolCalls(toolCall("call-1", DemoToolID, map[string]string{"value": "from-tool"}))
	case command == "use-big-tool" && !answered:
		return ToolCalls(toolCall("call-big", DemoToolID, map[string]string{"value": strings.Repeat(demoLine, demoBigBytes/len(demoLine)+1)}))
	}
	return Text("demo response: " + prompt)
}

// lastPrompt returns the text of the last user Message of a request, and
// whether a Tool Result follows it.
func lastPrompt(request models.ModelRequest) (prompt string, answered bool) {
	for _, message := range slices.Backward(request.Messages) {
		switch message.Role {
		case models.RoleToolResult:
			answered = true
		case models.RoleUser:
			return PromptText(message), answered
		}
	}
	return "", answered
}

// DemoEchoTool is the Tool DemoModel calls: it returns its "value" argument.
func DemoEchoTool() models.Tool {
	return MustTool(DemoToolID, "Returns the value passed to it.", models.ToolEffectUnspecified, func(_ context.Context, in struct {
		Value string `json:"value" description:"text to echo back"`
	}) (string, error) {
		return in.Value, nil
	})
}

// DemoModel and EchoModel each implement an Extension, which the compiler checks here.
var (
	_ models.Model = DemoModel{}
	_ models.Model = EchoModel{}
)
