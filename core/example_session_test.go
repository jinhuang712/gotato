package core_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wire"
	"github.com/jinhuang712/gotato/models/wiretest"
)

// Every step of a Run is an Event, a Go type. Subscribe before Prompt.
func ExampleSession_SubscribeRun() {
	s, err := core.NewSession(context.Background(), core.WithModel(echo{})) // echo is the Model the package example writes
	if err != nil {
		panic(err)
	}
	defer func() { _ = s.Close(context.Background()) }()
	ctx := context.Background()

	sub, _ := s.SubscribeRun(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			event, err := sub.Next(ctx) // io.EOF once the Run's stream has ended
			if err != nil {
				return
			}
			switch e := event.(type) {
			case core.TextDelta:
				fmt.Print(e.Text)
			case core.RunEnded:
				fmt.Println("\nstatus:", e.Status)
			}
		}
	}()
	if _, err := s.Prompt(ctx, models.UserMessage("hello")); err != nil {
		panic(err)
	}
	<-done
	// Output:
	// echo: hello
	// status: completed
}

// A real model through the model bridge, and a tool. The README shows this code with
// an Anthropic key; here the endpoint is a fake endpoint that speaks the same
// wire API, so the test needs no key and no network.
func Example_modelAndTool() {
	fake := httptest.NewServer(wiretest.New())
	defer fake.Close()

	// 1. A model: a wire API, where to send it, and what the model is.
	m, err := wire.New(
		wire.AnthropicMessages{}, // or ChatCompletions{}, Responses{}, or Gemini{}
		wire.Connection{
			Endpoint: fake.URL + "/v1/messages", // the complete URL
			APIKey:   "test-key",                // the README reads it from the environment
		},
		models.ModelConfig{
			Name:  "claude-sonnet-5-5",
			Facts: models.ModelFacts{Window: models.WindowTokens(200_000)},
		},
	)
	if err != nil {
		panic(err)
	}
	// 2. A tool is a Go function. Its input type becomes the schema the model sees.
	weather, err := models.NewFuncTool("weather", "Returns the weather of a city.", func(_ context.Context, in struct {
		City string `json:"city" description:"the city to look up"`
	}) (string, error) {
		return "sunny in " + in.City, nil
	})
	if err != nil {
		panic(err)
	}
	// 3. A Session is one conversation: the model, an instruction and the tools.
	s, err := core.NewSession(
		context.Background(),
		core.WithModel(m),
		core.WithInstruction("You are a helpful assistant."),
		core.WithTools(weather),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = s.Close(context.Background()) }()

	// 4. Ask. Prompt runs the loop (model, tools, model, ...) and returns the final reply.
	// "use-tool" makes the fake endpoint call the first tool; a real model decides for itself.
	result, err := s.Prompt(context.Background(), models.UserMessage("use-tool"))
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Status, result.Metrics.ToolCalls, strings.HasPrefix(models.TextOf(*result.FinalMessage), "tool said: sunny in"))
	// Output: completed 1 true
}
