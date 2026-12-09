package host_test

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// researcher is a Model written here, in a few lines: it calls the tool
// "lookup" once for every prompt, then answers "done". It keeps the text of
// the first Message of the last request it was sent. A real Model comes from models/wire.
type researcher struct{ firstMessage *string }

func (researcher) Config() models.ModelConfig { return models.ModelConfig{} }

func (m researcher) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	*m.firstMessage = models.TextOf(request.Messages[0])
	events := []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "done"},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}
	if request.Messages[len(request.Messages)-1].Role == models.RoleUser {
		events = []models.ModelEvent{
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "call", ToolID: "lookup", Arguments: []byte(`{}`)}},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
		}
	}
	return &researchStream{events: events}, nil
}

type researchStream struct{ events []models.ModelEvent }

func (s *researchStream) Recv(context.Context) (models.ModelEvent, error) {
	if len(s.events) == 0 {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[0]
	s.events = s.events[1:]
	return event, nil
}

func (*researchStream) Close() error { return nil }

// Compact closes the old part of a Session into a Segment: the user's Messages
// and each reply word for word, one line per tool call since no Recap is
// written, and none of the tool results. The next request holds the Segment in their place, and the Agent
// can read the originals back.
func ExampleRunner_Compact() {
	ctx := context.Background()
	lookup, err := models.NewFuncTool("lookup", "Looks something up.", func(context.Context, struct{}) (string, error) {
		return strings.Repeat("a long page of search results ", 200), nil
	})
	if err != nil {
		panic(err)
	}
	var first string
	profiles := profile.NewRegistry(nil)
	err = profiles.RegisterAgentProfileInline(profile.AgentProfile{
		Name: "default", Model: researcher{&first}, Tools: []models.Tool{lookup},
	})
	if err != nil {
		panic(err)
	}
	memory := store.NewMemoryStore()
	runner, err := host.New(host.Config{
		Store:        store.Store{Records: memory, Liveness: memory},
		Profiles:     profiles,
		DefaultAgent: "default",
	})
	if err != nil {
		panic(err)
	}
	defer func() { _ = runner.Close(ctx) }()

	var id string
	for _, prompt := range []string{"one", "two", "three", "four"} {
		run, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: prompt})
		if err != nil {
			panic(err)
		}
		id = run.SessionID
	}
	// Keep the last two Messages as they are, and close the rest.
	result, err := runner.Compact(ctx, id, compaction.CompactConfig{KeepMessages: 2})
	if err != nil {
		panic(err)
	}
	fmt.Println("smaller:", result.TokensAfter < result.TokensBefore) // the estimates vary a little with IDs and times

	if _, err := runner.Run(ctx, host.RunRequest{SessionID: id, Prompt: "five"}); err != nil {
		panic(err)
	}
	fmt.Println("the next request starts with:", first[:len("<segment n=\"1\"")])
	// Output:
	// smaller: true
	// the next request starts with: <segment n="1"
}
