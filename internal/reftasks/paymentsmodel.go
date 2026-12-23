package reftasks

import (
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// paymentsModel plays the payments check without a provider: it calls the
// tools the prompts ask for, answers a question from whatever the request still
// holds, and writes a Recap that keeps the Tool Results (faithful) or does not.
type paymentsModel struct{ faithful bool }

func (m paymentsModel) play(request models.ModelRequest) testkit.Script {
	if len(request.Messages) == 0 {
		return testkit.Text("nothing to do")
	}
	last := request.Messages[len(request.Messages)-1]
	if last.Role == models.RoleToolResult {
		return testkit.Text("Done.")
	}
	ask := models.TextOf(last)
	question, asked := strings.CutPrefix(ask, QuestionPrefix)
	switch {
	case strings.HasPrefix(ask, text.RecapAskPrefix):
		return testkit.Text(m.recap(request))
	case asked:
		return testkit.Text(answerFrom(question, request))
	case strings.Contains(ask, "Why?"):
		return testkit.ToolCalls(
			models.ToolCall{ID: "c1", ToolID: "payments.get_batch", Arguments: []byte(`{"batch_id":"B-20261018-07"}`)},
			models.ToolCall{ID: "c2", ToolID: "logs.query", Arguments: []byte(`{"order":"O-88213"}`)},
			models.ToolCall{ID: "c3", ToolID: "logs.query", Arguments: []byte(`{"order":"O-88347"}`)},
			models.ToolCall{ID: "c4", ToolID: "logs.query", Arguments: []byte(`{"order":"O-88502"}`)},
			models.ToolCall{ID: "c5", ToolID: "orders.search", Arguments: []byte(`{"ids":["O-88213","O-88347","O-88502"]}`)},
		)
	case strings.Contains(ask, "Retry"):
		return testkit.ToolCalls(models.ToolCall{ID: "c6", ToolID: "payments.retry", Arguments: []byte(`{"order":"O-88502"}`)})
	}
	return testkit.Text("You are welcome.")
}

// recap writes the Recap; when faithful it keeps the line of each Tool Result
// in the request that holds its outcome, its last, as a model keeps the facts
// and leaves the steps that led to them.
func (m paymentsModel) recap(request models.ModelRequest) string {
	var b strings.Builder
	b.WriteString("## What happened\n- Found why 3 charges of batch B-20261018-07 failed; retried O-88502 at the user's request.\n")
	if m.faithful {
		b.WriteString("## Key facts\n")
		for _, result := range testkit.ToolResults(request) {
			lines := strings.Split(strings.TrimSpace(result), "\n")
			b.WriteString("- " + lines[len(lines)-1] + "\n")
		}
	}
	b.WriteString("## Open items\n- O-88213 and O-88347 were left alone.\n")
	return b.String()
}

// answerFrom answers a question of the check with its fact when the request
// still holds the field the fact is in.
func answerFrom(question string, request models.ModelRequest) string {
	for _, known := range paymentsQuestions {
		if known.Ask == question && holds(request, known.field) {
			return "It is " + known.Want + "."
		}
	}
	return "unknown"
}

// holds reports whether a Message of the request holds field.
func holds(request models.ModelRequest, field string) bool {
	return slices.ContainsFunc(request.Messages, func(message models.Message) bool {
		return strings.Contains(testkit.MessageText(message), field)
	})
}
