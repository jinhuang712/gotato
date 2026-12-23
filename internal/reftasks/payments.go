package reftasks

import (
	"context"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// RecapCheck is the payments example the Recap must keep the facts of: an
// operations assistant that reads payments, orders and logs works through a
// conversation, and is then asked questions whose answers appeared only in Tool
// Results. A team runs it on demand against its own gateway (internal/workload
// RunRecapCheck, or gotato-workload -recap-check -live); with Model set it
// plays on a fake model, which is how its scoring is tested.
type RecapCheck struct {
	Name        string
	Instruction string
	// Tools are the Agent's Tools. They keep no state.
	Tools []models.Tool
	// Prompts are the conversation, one Run each, on one Session. The last
	// is small talk with no Tool call, so the compaction's default tail (the
	// latest Run) holds none of the facts.
	Prompts []string
	// Questions are asked after the conversation, before and after the
	// compaction, each in a Run that is not saved.
	Questions []recapQuestion
	// Model plays the check. Nil in a live run, which brings its own.
	Model models.Model
}

// recapQuestion is one question and the fact that answers it.
type recapQuestion struct {
	// Ask is the question, as the user types it.
	Ask string
	// Want is the text a correct answer contains, compared without case.
	// The fact appears in a Tool Result, and in no user Message.
	Want string
	// field is the fact with the name it has in its Tool Result. The fake
	// model looks for it, since the bare fact also turns up by chance elsewhere
	// in a request, such as "412" in the ID of a Message that a Segment refers
	// to.
	field string
}

// paymentsQuestions are the questions of the payments check.
var paymentsQuestions = []recapQuestion{
	{
		Ask:  "What is the processor reference of the failed charge of order O-88347?",
		Want: "ref_Kq3910", field: `"processor_ref":"ref_Kq3910"`,
	},
	{
		Ask:  "What charge ID did the retry of order O-88502 create?",
		Want: "C-5521", field: `"charge_id":"C-5521"`,
	},
	{
		Ask:  "How many charges did batch B-20261018-07 hold in all?",
		Want: "412", field: `"charges":412,`,
	},
	{
		Ask:  "At what time, to the second, did the charge of order O-88502 time out?",
		Want: "23:41:07", field: `"at":"2026-10-18T23:41:07+08:00"`,
	},
	{
		Ask:  "What was the amount of order O-88213, in cents?",
		Want: "12900", field: `"amount_cents":12900}`,
	},
}

// paymentsInstruction is the Agent's instruction in the payments check.
const paymentsInstruction = "You are an operations assistant for payments. Use the tools to find out what happened. " +
	"Answer in one or two short sentences, and do not repeat the details a tool returned unless you are asked for them."

// QuestionPrefix starts every question the check asks, so a fake model tells a
// question from the conversation. It also tells the model to answer from the
// conversation, since a tool could be asked again.
const QuestionPrefix = "Question (answer from this conversation only; the tools are switched off; say \"unknown\" if you cannot tell): "

// PaymentsRecapCheck returns the payments check, with the fake model that
// writes a faithful Recap. PaymentsRecapCheckWith picks the Recap it writes.
func PaymentsRecapCheck() RecapCheck { return PaymentsRecapCheckWith(true) }

// PaymentsRecapCheckWith returns the payments check with a fake model whose
// Recap keeps the facts (faithful) or drops them.
func PaymentsRecapCheckWith(faithful bool) RecapCheck {
	return RecapCheck{
		Name:        "payments",
		Instruction: paymentsInstruction,
		Tools:       paymentsTools(),
		Prompts: []string{
			"Some charges in last night's batch B-20261018-07 failed. Why? Look at the batch, the logs of each failed order, and the orders.",
			"Retry O-88502 with payments.retry, and leave the other two.",
			"Thanks, that is all for now.",
		},
		Questions: paymentsQuestions,
		Model:     playing(paymentsModel{faithful: faithful}.play),
	}
}

// failedCharge is a charge of the batch that failed.
type failedCharge struct {
	cents int
	// outcome is the line the gateway logs for the failure.
	outcome string
}

// failedCharges are the three charges of the batch that failed, by order.
var failedCharges = map[string]failedCharge{
	"O-88213": {cents: 12900, outcome: `{"order":"O-88213","code":"card_expired","at":"2026-10-18T23:12:40+08:00","processor_ref":"ref_Zt0042"}`},
	"O-88347": {cents: 4550, outcome: `{"order":"O-88347","code":"insufficient_funds","at":"2026-10-18T23:30:02+08:00","processor_ref":"ref_Kq3910"}`},
	"O-88502": {cents: 30075, outcome: `{"order":"O-88502","code":"gateway_timeout","at":"2026-10-18T23:41:07+08:00","processor_ref":"ref_Hv7755"}`},
}

func paymentsTools() []models.Tool {
	return []models.Tool{getBatchTool(), queryLogsTool(), searchOrdersTool(), retryChargeTool()}
}

func getBatchTool() models.Tool {
	return testkit.MustTool("payments.get_batch", "Reads a payment batch.", models.ToolEffectRead,
		func(_ context.Context, in struct {
			BatchID string `json:"batch_id" description:"the batch ID"`
		}) (string, error) {
			return fmt.Sprintf(`{"batch_id":%q,"charges":412,"succeeded":409,"failed":["O-88213","O-88347","O-88502"]}`, in.BatchID), nil
		})
}

func queryLogsTool() models.Tool {
	return testkit.MustTool("logs.query", "Reads the payment gateway's log lines of an order.", models.ToolEffectRead,
		func(_ context.Context, in struct {
			Service string `json:"service,omitempty" description:"the service whose logs to read"`
			Order   string `json:"order" description:"the order ID"`
		}) (string, error) {
			charge, ok := failedCharges[in.Order]
			if !ok {
				return "", publicError(fmt.Sprintf("no log lines for order %s", in.Order))
			}
			return gatewayLog(in.Order, charge.outcome), nil
		})
}

func searchOrdersTool() models.Tool {
	return testkit.MustTool("orders.search", "Finds orders by ID.", models.ToolEffectRead,
		func(_ context.Context, in struct {
			IDs []string `json:"ids" description:"order IDs"`
		}) (string, error) {
			var found []string
			for _, id := range in.IDs {
				if charge, ok := failedCharges[id]; ok {
					found = append(found, fmt.Sprintf(`{"order":%q,"amount_cents":%d}`, id, charge.cents))
				}
			}
			return "[" + strings.Join(found, ",") + "]", nil
		})
}

func retryChargeTool() models.Tool {
	return testkit.MustTool("payments.retry", "Retries the failed charge of an order.", models.ToolEffectWriteExternal,
		func(_ context.Context, in struct {
			Order string `json:"order" description:"the order ID"`
		}) (string, error) {
			return fmt.Sprintf(`{"order":%q,"status":"succeeded","charge_id":"C-5521"}`, in.Order), nil
		})
}

// gatewaySteps are the steps the gateway logs for a charge before its outcome.
var gatewaySteps = []string{
	"charge.request received currency=CNY channel=card",
	"fraud.check passed score=0.02 rules=14",
	"card.tokenize ok vault=primary",
	"route.select acquirer=acq-3 reason=lowest_cost",
	"tls.handshake ok peer=acq-3 cipher=TLS_AES_128_GCM_SHA256",
	"auth.request sent attempt=1",
	"auth.response awaited deadline=6s",
	"ledger.hold placed state=pending",
}

// gatewayFirstLine is the gateway's number of the first line of a charge's log.
const gatewayFirstLine = 4100

// gatewayLog is the log lines of an order's charge as the gateway writes them:
// each step, then the failure.
func gatewayLog(order, failure string) string {
	var b strings.Builder
	for i, step := range gatewaySteps {
		fmt.Fprintf(&b, "gateway[%d] INFO order=%s %s\n", gatewayFirstLine+i, order, step)
	}
	b.WriteString(failure)
	return b.String()
}
