package reftasks

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

var customerID = regexp.MustCompile(`\bC-\d+\b`)

// playSupport plays the support case from the request alone, the way a
// careful model would: one step per Turn, each chosen from the tool results
// so far.
func playSupport(request models.ModelRequest) testkit.Script {
	prompt, steps := lastRun(request.Messages)
	call := func(toolID string, arguments map[string]string) testkit.Script {
		return testkit.Call(nextCall(request), toolID, arguments)
	}
	if len(steps) == 0 {
		return call(CustomerOrdersID, map[string]string{"customer_id": customerID.FindString(prompt)})
	}
	last := steps[len(steps)-1]
	if !last.succeeded() {
		return testkit.Text("I could not finish the case: " + last.result.SafeError)
	}
	switch last.call.ToolID {
	case CustomerOrdersID:
		id, ok := newestOrder(last.text)
		if !ok {
			return testkit.Text("The customer has no orders.")
		}
		return call(OrderDetailsID, map[string]string{"id": id})
	case OrderDetailsID:
		return call(PolicySearchID, map[string]string{"query": "refund for an item that arrived damaged"})
	case PolicySearchID:
		order, sku, ok := damagedItem(prompt, steps)
		if !ok {
			return testkit.Text("The customer's most recent order has no item matching the case.")
		}
		return call(OrderRefundID, map[string]string{"order_id": order, "sku": sku, "reason": "arrived damaged"})
	case OrderRefundID:
		return testkit.Text(refundReport(last.text))
	}
	return testkit.Text("I could not finish the case.")
}

// newestOrder is the ID of the order placed last of the listed ones, if any.
func newestOrder(listing string) (string, bool) {
	type summary struct{ ID, Placed string }
	listed := decoded[struct{ Orders []summary }](listing).Orders
	if len(listed) == 0 {
		return "", false
	}
	return slices.MaxFunc(listed, func(a, b summary) int { return cmp.Compare(a.Placed, b.Placed) }).ID, true
}

// damagedItem is the item that the prompt names, in the order the Run has
// read.
func damagedItem(prompt string, steps []step) (orderID, sku string, ok bool) {
	for _, taken := range steps {
		if taken.call.ToolID != OrderDetailsID {
			continue
		}
		order := decoded[supportOrder](taken.text)
		for _, item := range order.Items {
			if mentionsItem(prompt, item.Name) {
				return order.ID, item.SKU, true
			}
		}
	}
	return "", "", false
}

// refundReport is the answer to the support lead, from the refund's result.
func refundReport(result string) string {
	refund := decoded[supportRefund](result)
	return fmt.Sprintf("Order %s, the customer's most recent, was delivered within the %d days policy RR-3 allows for damaged items. "+
		"I refunded the teapot (%s, %.2f USD) to the original payment method; refund ID %s.",
		refund.OrderID, refundWindowDays, refund.SKU, refund.Amount, refund.RefundID)
}

// shortWord is the length up to which a word of an item's name does not tell
// the item, such as "set" or "0.8".
const shortWord = 4

// mentionsItem reports whether the prompt names the item by one of the words
// of its name, such as "teapot".
func mentionsItem(prompt, name string) bool {
	lower := strings.ToLower(prompt)
	for _, word := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == ' ' || r == ',' }) {
		if len(word) > shortWord && containsWord(lower, word) {
			return true
		}
	}
	return false
}
