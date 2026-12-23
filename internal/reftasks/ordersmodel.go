package reftasks

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// ordersModel plays every task that looks up orders, from the request alone.
// After a user prompt it looks up the first order the prompt names, or
// answers. After a tool result it answers from it, retries a call Gotato
// refused, or moves to the next order the prompt names when the lookup failed.
type ordersModel struct {
	// wrongFirstCall gives its first call after a prompt an argument that the
	// schema refuses.
	wrongFirstCall bool
}

var orderNumber = regexp.MustCompile(`(?i)\border (\d+)`)

func (m ordersModel) play(request models.ModelRequest) testkit.Script {
	prompt, steps := lastRun(request.Messages)
	ids := orderNumbers(prompt)
	lookUp := func(argument, id string) testkit.Script {
		return testkit.Call(nextCall(request), ordersLookupID, map[string]string{argument: id})
	}
	if len(steps) == 0 {
		switch {
		case len(ids) > 0 && m.wrongFirstCall:
			return lookUp("order", ids[0])
		case len(ids) > 0:
			return lookUp("id", ids[0])
		case strings.Contains(strings.ToLower(prompt), "which order numbers"):
			return testkit.Text("You asked about orders " + strings.Join(askedOrders(request.Messages), ", ") + ".")
		default:
			return testkit.Text("Noted.")
		}
	}
	last := steps[len(steps)-1]
	if last.succeeded() {
		found := decoded[map[string]string](last.text)
		return testkit.Text("Order " + found["id"] + " is " + found["status"] + ".")
	}
	// A refused call is retried with the right argument; a failed lookup
	// moves to the next order the prompt names, if any.
	if refused(last) && len(ids) > 0 {
		return lookUp("id", ids[0])
	}
	if tried := len(slices.DeleteFunc(steps, refused)); tried < len(ids) {
		return lookUp("id", ids[tried])
	}
	return testkit.Text("I could not find that order: " + last.result.SafeError)
}

func orderNumbers(text string) []string {
	var ids []string
	for _, match := range orderNumber.FindAllStringSubmatch(text, -1) {
		ids = append(ids, match[1])
	}
	return ids
}

// askedOrders lists, once each, the orders the user's prompts named, leaving
// out a prepared history's orders.
func askedOrders(messages []models.Message) []string {
	var ids []string
	for _, message := range messages {
		if message.Role != models.RoleUser {
			continue
		}
		for _, id := range orderNumbers(testkit.PromptText(message)) {
			if !slices.Contains(ids, id) && !historyOrder(id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// refused reports whether Gotato refused a call before the tool ran. The
// model sees only what a provider receives, which leaves out
// ToolResult.Executed, so it reads the error code the refusal starts with.
func refused(s step) bool {
	return strings.HasPrefix(s.result.SafeError, string(models.CodeToolArgumentFailure)) ||
		strings.HasPrefix(s.result.SafeError, string(models.CodeToolResolutionFailure))
}
