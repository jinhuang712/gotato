package reftasks_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/models"
)

// A Tool of a task that refuses a call says why in words the model can act on.
// Any other error reaches the model as "tool failed" alone.
func TestARefusalOfATasksToolReachesTheModel(t *testing.T) {
	for _, refusal := range []struct {
		tools         []models.Tool
		id, arguments string
	}{
		{tools: reftasks.LookupTask().Tools, id: "orders.lookup", arguments: `{"id":"7"}`},
		{tools: reftasks.SupportTools(), id: reftasks.CustomerOrdersID, arguments: `{"customer_id":"C-1"}`},
		{tools: reftasks.SupportTools(), id: reftasks.OrderDetailsID, arguments: `{"id":"A-1"}`},
		{tools: reftasks.SupportTools(), id: reftasks.OrderRefundID, arguments: `{"order_id":"A-1","sku":"CT-200","reason":"cracked"}`},
		{tools: reftasks.SupportTools(), id: reftasks.OrderRefundID, arguments: `{"order_id":"A-5208","sku":"CT-200","reason":"cracked"}`},
		{tools: reftasks.SupportTools(), id: reftasks.OrderRefundID, arguments: `{"order_id":"A-5531","sku":"XX-1","reason":"cracked"}`},
		{tools: reftasks.PaymentsRecapCheck().Tools, id: "logs.query", arguments: `{"order":"O-1"}`},
		{tools: reftasks.LiveLongSession(2).Tools, id: "logs.read", arguments: `{"cursor":"1-1-0"}`},
	} {
		tool := toolNamed(t, refusal.tools, refusal.id)
		_, err := tool.Execute(context.Background(), models.ToolUse{Arguments: []byte(refusal.arguments)}, nil)
		if err == nil {
			t.Errorf("%s took %s", refusal.id, refusal.arguments)
			continue
		}
		if text := core.PublicText(err, "tool failed"); text == "tool failed" {
			t.Errorf("%s refused %s with %q, and the model reads %q", refusal.id, refusal.arguments, err, text)
		}
	}
}

func toolNamed(t *testing.T, tools []models.Tool, id string) models.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Spec().ID == id {
			return tool
		}
	}
	t.Fatalf("no Tool %s", id)
	return nil
}
