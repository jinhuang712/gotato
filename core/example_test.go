package core_test

import (
	"context"
	"fmt"
	"io"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// echo is a Model written here, in a few lines: it answers "echo: " and the
// last user text. A Model is two methods and its stream is two more; a real
// one comes from models/wire.
type echo struct{}

// Config states nothing: no window, no retention, no sampling.
func (echo) Config() models.ModelConfig { return models.ModelConfig{} }

// Stream answers one call with a text and the end of the Turn.
func (echo) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	last := request.Messages[len(request.Messages)-1]
	return &reply{events: []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "echo: " + models.TextOf(last)},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}, nil
}

// reply is the stream of one call: its events, then io.EOF.
type reply struct{ events []models.ModelEvent }

func (r *reply) Recv(context.Context) (models.ModelEvent, error) {
	if len(r.events) == 0 {
		return models.ModelEvent{}, io.EOF
	}
	event := r.events[0]
	r.events = r.events[1:]
	return event, nil
}

func (*reply) Close() error { return nil }

// A Session needs only a Model. Prompt returns when the Run settles.
func Example() {
	s, err := core.NewSession(
		context.Background(),
		core.WithModel(echo{}), // any models.Model
		core.WithInstruction("You are a helpful assistant."),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = s.Close(context.Background()) }()

	result, err := s.Prompt(context.Background(), models.UserMessage("hello"))
	if err != nil {
		panic(err)
	}
	fmt.Println(models.TextOf(*result.FinalMessage))
	// Output: echo: hello
}
