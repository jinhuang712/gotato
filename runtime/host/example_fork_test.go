package host_test

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// recall is a Model written here, in a few lines: it answers with every user
// text its request holds, so a reply shows the history the Session sent. A
// real Model comes from models/wire.
type recall struct{}

func (recall) Config() models.ModelConfig { return models.ModelConfig{} }

func (recall) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	var texts []string
	for _, m := range request.Messages {
		if m.Role == models.RoleUser {
			texts = append(texts, models.TextOf(m))
		}
	}
	return &recallStream{events: []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: strings.Join(texts, ", ")},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}, nil
}

type recallStream struct{ events []models.ModelEvent }

func (s *recallStream) Recv(context.Context) (models.ModelEvent, error) {
	if len(s.events) == 0 {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[0]
	s.events = s.events[1:]
	return event, nil
}

func (*recallStream) Close() error { return nil }

// Fork copies a Session into a new one that goes on from the same history.
// The two then go their own ways: neither sees what the other is told next.
func ExampleRunner_Fork() {
	ctx := context.Background()
	profiles := profile.NewRegistry(nil)
	if err := profiles.RegisterAgentProfileInline(profile.AgentProfile{Name: "default", Model: recall{}}); err != nil {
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

	parent, err := runner.Run(ctx, host.RunRequest{Prompt: "plan a trip"})
	if err != nil {
		panic(err)
	}
	child, err := runner.Fork(ctx, host.ForkRequest{SessionID: parent.SessionID}) // an empty ID picks a new one
	if err != nil {
		panic(err)
	}
	inChild, err := runner.Run(ctx, host.RunRequest{SessionID: child.ID, Prompt: "by train"})
	if err != nil {
		panic(err)
	}
	inParent, err := runner.Run(ctx, host.RunRequest{SessionID: parent.SessionID, Prompt: "by plane"})
	if err != nil {
		panic(err)
	}
	fmt.Println("child: ", inChild.FinalText)
	fmt.Println("parent:", inParent.FinalText)
	// Output:
	// child:  plan a trip, by train
	// parent: plan a trip, by plane
}
