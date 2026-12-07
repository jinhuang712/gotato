package host_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/store"
)

// listener is a Model written here, in a few lines: it answers with every
// user text its request holds, so a reply shows what the Session remembered.
// A real Model comes from models/wire.
type listener struct{}

func (listener) Config() models.ModelConfig { return models.ModelConfig{} }

func (listener) Stream(_ context.Context, request models.ModelRequest) (models.ModelStream, error) {
	var heard []string
	for _, m := range request.Messages {
		if m.Role == models.RoleUser {
			heard = append(heard, models.TextOf(m))
		}
	}
	return &heardStream{events: []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "heard " + strings.Join(heard, ", ")},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}, nil
}

type heardStream struct{ events []models.ModelEvent }

func (s *heardStream) Recv(context.Context) (models.ModelEvent, error) {
	if len(s.events) == 0 {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[0]
	s.events = s.events[1:]
	return event, nil
}

func (*heardStream) Close() error { return nil }

// newPersistentRunner is a Runner whose Sessions live in files under dir.
func newPersistentRunner(dir string) (*host.Runner, error) {
	files, err := store.NewFileStore(dir)
	if err != nil {
		return nil, err
	}
	profiles := profile.NewRegistry(nil)
	if err := profiles.RegisterAgentProfileInline(profile.AgentProfile{Name: "default", Model: listener{}}); err != nil {
		return nil, err
	}
	return host.New(host.Config{
		Store:        store.Store{Records: files, Liveness: files},
		Profiles:     profiles,
		DefaultAgent: "default",
	})
}

// A Session kept in a file store outlives its Runner: a second Runner on the
// same directory, here or in another process, goes on from what the first saved.
func ExampleRunner_Run_persistent() {
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "gotato-example-")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	dir = filepath.Join(dir, "sessions")

	first, err := newPersistentRunner(dir)
	if err != nil {
		panic(err)
	}
	one, err := first.Run(ctx, host.RunRequest{Prompt: "hello"})
	if err != nil {
		panic(err)
	}
	if err := first.Close(ctx); err != nil { // the first Runner is gone
		panic(err)
	}

	second, err := newPersistentRunner(dir)
	if err != nil {
		panic(err)
	}
	defer func() { _ = second.Close(ctx) }()
	two, err := second.Run(ctx, host.RunRequest{SessionID: one.SessionID, Prompt: "again"})
	if err != nil {
		panic(err)
	}
	fmt.Println(one.FinalText)
	fmt.Println(two.FinalText)
	// Output:
	// heard hello
	// heard hello, again
}
