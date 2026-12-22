package core_test

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// orders is a ToolSet: a named group of Tools from one source, such as an MCP
// server. Its Tools are resolved when a Run starts, so they may differ between
// Runs.
type orders struct{ lookup models.Tool }

func (orders) Spec() models.ToolSetSpec {
	return models.ToolSetSpec{Name: "orders", Description: "Order lookup"}
}

func (o orders) Tools(context.Context) ([]models.Tool, error) { return []models.Tool{o.lookup}, nil }

// shopper is a Model written here, in a few lines, that plays one script: it
// finds orders.lookup with pick, runs it with call, and answers. It keeps the
// IDs of the tools each request offered. A real Model decides this itself.
type shopper struct{ offered *[][]string }

func (shopper) Config() models.ModelConfig { return models.ModelConfig{} }

func (m shopper) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	var ids []string
	for _, spec := range request.Tools {
		ids = append(ids, spec.ID)
	}
	slices.Sort(ids)
	*m.offered = append(*m.offered, ids)
	call := func(tool, arguments string) []models.ModelEvent {
		return []models.ModelEvent{
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "c", ToolID: tool, Arguments: []byte(arguments)}},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
		}
	}
	script := [][]models.ModelEvent{
		call(models.PickToolName, `{"query":"orders.lookup"}`),
		call(models.CallToolName, `{"name":"orders.lookup","parameters":{"number":7}}`),
		{
			{Kind: models.ModelEventKindTextDelta, Text: "Order 7 has shipped."},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
		},
	}
	return &shopStream{events: script[len(*m.offered)-1]}, nil
}

type shopStream struct{ events []models.ModelEvent }

func (s *shopStream) Recv(context.Context) (models.ModelEvent, error) {
	if len(s.events) == 0 {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[0]
	s.events = s.events[1:]
	return event, nil
}

func (*shopStream) Close() error { return nil }

// A ToolSet is installed by WithToolSet, and its Tools are not sent to the
// Model. The Model sees pick, whose description lists what is available, and
// call: it finds the Tools it needs by name or by a query and runs them. A
// Session with many Tools thus keeps its requests small, and its Tool list
// stays the same.
func ExampleWithToolSet() {
	ctx := context.Background()
	lookup, err := models.NewFuncTool("lookup", "Looks up an order by number.",
		func(_ context.Context, in struct {
			Number int `json:"number"`
		}) (string, error) {
			return fmt.Sprintf("order %d: shipped", in.Number), nil
		})
	if err != nil {
		panic(err)
	}
	var offered [][]string
	s, err := core.NewSession(ctx, core.WithModel(shopper{&offered}), core.WithToolSet(orders{lookup}))
	if err != nil {
		panic(err)
	}
	defer func() { _ = s.Close(ctx) }()

	result, err := s.Prompt(ctx, models.UserMessage("where is order 7?"))
	if err != nil {
		panic(err)
	}
	for i, ids := range offered {
		fmt.Println("request", i+1, "offered", ids)
	}
	fmt.Println(models.TextOf(*result.FinalMessage))
	// Output:
	// request 1 offered [call pick]
	// request 2 offered [call pick]
	// request 3 offered [call pick]
	// Order 7 has shipped.
}
